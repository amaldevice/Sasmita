// Package acp wraps an Omniflow-ACP agent as an application-owned
// model.ModelProvider (ADR-0011). The adapter owns one ephemeral ACP session
// per Stream call; it never spawns processes in tests (use the injected
// acp.Adapter double), and production resolution goes through the default
// Omniflow registry or a generic stdio wrapper for custom commands.
package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"

	omniflowacp "github.com/Omniflow-id/Omniflow-ACP/pkg/acp"
	"github.com/Omniflow-id/Omniflow-ACP/pkg/adapters"

	"github.com/amaldevice/sasmita/internal/model"
)

var (
	ErrACPAdapterUnknown = errors.New("acp adapter is not registered")
	ErrACPMissingBinary  = errors.New("acp binary missing")
	ErrACPNotReady       = errors.New("acp adapter not ready")
)

// syntheticModelIDs are placeholder IDs that must never reach a CLI --model
// flag or session/set_model: only explicit profile/listed models are passed.
var syntheticModelIDs = map[string]bool{"gpt-test": true, "default": true}

// Adapter is the application-owned ModelProvider for kind "acp". It holds an
// already-resolved omniflow acp.Adapter so tests inject doubles without
// spawning subprocesses.
type Adapter struct {
	Inner   omniflowacp.Adapter
	ModelID string
	// Continuation is the explicit provider guarantee (#232). Zero (the
	// default for every current transport) means: no native continuation,
	// so an interrupted ACP run is never replayed.
	Continuation model.ACPContinuationGuarantee
}

var _ model.ModelProvider = Adapter{}
var _ model.ModelLister = Adapter{}

// ProviderKindAware lets the application service detect the wire format.
func (a Adapter) ProviderKind() string { return model.ProviderACP }

// ACPContinuationGuarantee exposes the provider contract (#232). A bare
// session ID is not a guarantee: all four terms must hold.
func (a Adapter) ACPContinuationGuarantee() model.ACPContinuationGuarantee {
	return a.Continuation
}

func (a Adapter) adapterName() string {
	if a.Inner == nil {
		return ""
	}
	return a.Inner.Name()
}

// Name identifies the adapter in diagnostics and the run timeline.
func (a Adapter) Name() string {
	name := a.adapterName()
	if name == "" {
		return "acp:unknown"
	}
	return "acp:" + name
}

// Capabilities exposes the underlying transport and feature flags so Settings
// can distinguish acp-stdio (interactive approval, images, usage) from cli
// (headless, no images, no usage) adapters.
func (a Adapter) Capabilities() omniflowacp.Capabilities {
	if a.Inner == nil {
		return omniflowacp.Capabilities{}
	}
	return a.Inner.Capabilities()
}

// Doctor runs the adapter readiness probe: binary on PATH plus the
// initialization handshake. It returns a typed error for missing binaries so
// Settings can surface a clear localized message.
func (a Adapter) Doctor(ctx context.Context) error {
	if a.Inner == nil {
		return fmt.Errorf("%w: no adapter resolved", ErrACPAdapterUnknown)
	}
	ensureLoginPATH()
	status := a.Inner.Doctor(ctx)
	if status.Available {
		return nil
	}
	msg := strings.TrimSpace(status.Message)
	if msg == "" {
		msg = fmt.Sprintf("adapter %q is not ready", a.adapterName())
	}
	if status.Error != nil && msg != "" {
		msg = fmt.Sprintf("%s: %s", msg, strings.TrimSpace(status.Error.Error()))
	}
	if strings.Contains(strings.ToLower(msg), "not found in path") ||
		strings.Contains(strings.ToLower(msg), "not found") && strings.Contains(strings.ToLower(msg), "binary") {
		return fmt.Errorf("%w: %s", ErrACPMissingBinary, msg)
	}
	return fmt.Errorf("%w: %s", ErrACPNotReady, msg)
}

// ListModels delegates to acp.ModelLister when the underlying adapter supports
// it (acp-stdio, mock). CLI-style adapters have no listing endpoint, so a
// single fallback entry is returned: the profile model when configured, else a
// safe "default" sentinel with all capabilities unknown. Placeholder IDs such
// as gpt-test are never forwarded.
func (a Adapter) ListModels(ctx context.Context) ([]model.ModelInfo, error) {
	if a.Inner == nil {
		return nil, ErrACPAdapterUnknown
	}
	if lister, ok := a.Inner.(omniflowacp.ModelLister); ok {
		infos, err := lister.ListModels(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]model.ModelInfo, 0, len(infos))
		for _, info := range infos {
			id := strings.TrimSpace(info.ID)
			if id == "" {
				continue
			}
			out = append(out, model.ModelInfo{ID: id})
		}
		return out, nil
	}
	id := strings.TrimSpace(a.ModelID)
	if id == "" || id == "gpt-test" {
		id = "default"
	}
	return []model.ModelInfo{{ID: id}}, nil
}

// Stream runs one ephemeral ACP session for a single turn: InitSession
// paired with a deferred CloseSession. Crash recovery does NOT replay an
// interrupted ACP turn (#232) unless an explicit continuation was proven;
// the loop records observations in the separate ACP checkpoint instead. The
// transcript carries Mode instructions via SystemPrompt; cli transports lack a
// dedicated system-prompt flag, so SystemPrompt is folded into Prompt for them.
func (a Adapter) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	if a.Inner == nil {
		return ErrACPAdapterUnknown
	}
	workDir, cleanup, err := resolveWorkDir(req.WorkDir)
	if err != nil {
		return err
	}
	defer cleanup()
	systemPrompt, prompt := serializeTranscript(req.Messages)
	caps := a.Inner.Capabilities()
	if caps.Transport == omniflowacp.TransportCLI && systemPrompt != "" {
		if prompt != "" {
			prompt = systemPrompt + "\n\n" + prompt
		} else {
			prompt = systemPrompt
		}
		systemPrompt = ""
	}
	// Image parts on the final user turn are resolved through the media store
	// into temporary files for acp-stdio transports only. CLI transports have
	// no image forwarding, so they never receive the files. Cleanup runs
	// unconditionally once the turn drains, so no image bytes linger on disk.
	images, cleanupImages, err := resolveACPImages(req.Messages, req.Media, caps.Transport == omniflowacp.TransportACPStdio)
	if err != nil {
		return err
	}
	defer cleanupImages()
	if req.Continuation != nil {
		// Finding 3: continuation requires the full explicit guarantee AND
		// an opaque ref distinct from the session ID. A session ID alone —
		// or a ref that merely repeats it — proves nothing.
		if !a.ACPContinuationGuarantee().Valid() || req.Continuation.ContinuationRef == "" ||
			req.Continuation.ContinuationRef == req.Continuation.ProviderSessionID {
			return fmt.Errorf("acp continuation not proven for session %q", req.Continuation.ProviderSessionID)
		}
	}
	sessionOpts := omniflowacp.SessionOptions{
		WorkDir: workDir,
		Model:   effectiveModel(req.Model, a.ModelID),
	}
	if req.Continuation != nil {
		sessionOpts.SessionID = req.Continuation.ProviderSessionID
		// Pass the caller's continuation cursor into InitSession so the
		// provider resumes from the last confirmed position, not from a
		// fresh transcript replay.
		meta := map[string]string{"continuation_ref": req.Continuation.ContinuationRef}
		if req.Continuation.Cursor != "" {
			meta["cursor"] = req.Continuation.Cursor
		}
		sessionOpts.Metadata = meta
	}
	session, err := a.Inner.InitSession(ctx, sessionOpts)
	if err != nil {
		return err
	}
	defer func() { _ = a.Inner.CloseSession(context.WithoutCancel(ctx), session.ID) }()
	// The synchronous ApprovalHandler owns every permission decision (#198):
	// it bridges to Sasmita's approval coordinator through the request's
	// neutral broker. The closure captures the run context, not the handler
	// context Omniflow-ACP invokes with (acp_stdio calls handlers with
	// context.Background()), so cancelling the run unblocks Authorize and the
	// transport readLoop instead of deadlocking. Nil broker stays nil: the
	// transport denies permission requests by default (fail closed).
	var handler omniflowacp.ApprovalHandler
	if req.ApprovalBroker != nil {
		broker, runCtx := req.ApprovalBroker, ctx
		handler = func(_ context.Context, payload omniflowacp.ToolCallPayload) omniflowacp.ApprovalDecision {
			return approvalDecisionOf(broker.RequestApproval(runCtx, model.ToolApprovalRequest{
				CallID:            strings.TrimSpace(payload.ID),
				ToolID:            acpToolID(payload.Name),
				Arguments:         payload.Arguments,
				ProviderSessionID: session.ID,
				AttemptID:         req.RunID,
			}))
		}
	}
	ch, err := a.Inner.SendPrompt(ctx, session, omniflowacp.Request{
		Prompt:          prompt,
		SystemPrompt:    systemPrompt,
		WorkDir:         workDir,
		Model:           effectiveModel(req.Model, a.ModelID),
		Images:          images,
		ApprovalHandler: handler,
	})
	if err != nil {
		if ctx.Err() != nil {
			_ = a.Inner.Cancel(context.WithoutCancel(ctx), session.ID)
			return ctx.Err()
		}
		return err
	}
	// If the run is cancelled while draining, unblock the adapter explicitly.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = a.Inner.Cancel(context.WithoutCancel(ctx), session.ID)
		case <-done:
		}
	}()
	providerID := a.Name()
	modelID := effectiveModel(req.Model, a.ModelID)
	// Continuation identity (finding 3): only a provider-supplied opaque
	// ref distinct from the session ID counts. Sources, in order: the
	// caller's proven continuation, then session metadata. Per-event Raw
	// payloads may refresh it below. Empty means the provider guarantees
	// nothing — the run then cannot be proven continuable.
	contRef := ""
	if req.Continuation != nil {
		contRef = req.Continuation.ContinuationRef
	}
	if ref := metadataRef(session.Metadata, "continuation_ref", "continuationRef"); ref != "" && ref != session.ID {
		contRef = ref
	}
	guaranteeValid := a.ACPContinuationGuarantee().Valid()
	for {
		select {
		case <-ctx.Done():
			_ = a.Inner.Cancel(context.WithoutCancel(ctx), session.ID)
			// Drain briefly so the adapter goroutine cannot block on send;
			// the run settles as cancelled, never failed.
			for range ch {
			}
			return ctx.Err()
		case ev, ok := <-ch:
			if !ok {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				return nil
			}
			// Provider-supplied continuation/ordering hints ride in the
			// event's Raw payload when the transport carries them; absent
			// Raw (every current transport) leaves them empty.
			evCont := parseEventContinuation(ev.Raw)
			if evCont.ref != "" && evCont.ref != session.ID {
				contRef = evCont.ref
			}
			switch ev.Type {
			case omniflowacp.EventMessageDelta:
				if ev.Text != "" {
					emit(model.StreamEvent{Kind: model.EventTextDelta, Text: ev.Text, ProviderSessionID: session.ID, AttemptID: req.RunID, ContinuationRef: contRef})
				}
			case omniflowacp.EventSessionCompleted:
				usage := &model.Usage{ProviderID: providerID, ModelID: modelID}
				if ev.Usage != nil {
					usage.InputTokens = int64(ev.Usage.InputTokens)
					usage.OutputTokens = int64(ev.Usage.OutputTokens)
					usage.CacheReadTokens = int64(ev.Usage.CacheReadTokens)
					usage.CacheWriteTokens = int64(ev.Usage.CacheWriteTokens)
				}
				emit(model.StreamEvent{Kind: model.EventUsage, Usage: usage})
			case omniflowacp.EventError:
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if ev.Error != nil {
					return errors.New(strings.TrimSpace(ev.Error.Error()))
				}
				return errors.New("acp session failed")
			case omniflowacp.EventToolCall:
				// Observed external-agent tool steps reach the timeline as
				// EventToolObserved; the loop surfaces them without running
				// Sasmita's built-in tool dispatcher.
				if ev.ToolCall != nil {
					args := append([]byte(nil), ev.ToolCall.Arguments...)
					tc := &model.ToolCall{
						ID:                strings.TrimSpace(ev.ToolCall.ID),
						Name:              acpToolID(ev.ToolCall.Name),
						Input:             args,
						ProviderSessionID: session.ID,
						AttemptID:         req.RunID,
						ContinuationRef:   contRef,
						ObservedAt:        ev.Timestamp,
					}
					// Seq/cursor are populated only from provider-supplied
					// Raw fields, and SeqGuaranteed only under the explicit
					// continuation guarantee — Sasmita never invents
					// ordering to dedupe on (#232, finding 3).
					if evCont.hasSeq {
						tc.Seq = evCont.seq
						tc.HasSeq = true
						tc.SeqGuaranteed = guaranteeValid
					}
					if evCont.cursor != "" {
						tc.Cursor = evCont.cursor
					} else if req.Continuation != nil {
						tc.Cursor = req.Continuation.Cursor
					}
					emit(model.StreamEvent{Kind: model.EventToolObserved, ProviderSessionID: session.ID, AttemptID: req.RunID, ContinuationRef: contRef, ToolCall: tc})
				}
				continue
			case omniflowacp.EventToolApprovalRequired:
				// The synchronous ApprovalHandler owns the decision (#198);
				// stream events carry no verdict.
				continue
			}
		}
	}
}

// resolveWorkDir returns an existing directory for ACP execution: req.WorkDir
// when it is a valid directory, else an isolated empty temporary directory.
// It never falls back to os.Getwd() or a file attachment path. When no
// scratch directory can be created it fails closed with an error instead of
// running the agent in an unknown directory.
func resolveWorkDir(reqWorkDir string) (string, func(), error) {
	noop := func() {}
	if dir := strings.TrimSpace(reqWorkDir); dir != "" {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir, noop, nil
		}
	}
	tmp, err := os.MkdirTemp("", "sasmita-acp-*")
	if err != nil {
		return "", noop, fmt.Errorf("acp scratch directory: %w", err)
	}
	return tmp, func() { _ = os.RemoveAll(tmp) }, nil
}

// serializeTranscript splits system messages into SystemPrompt and renders the
// rest as a plain-text transcript turn ("Role: text" lines). Raw provider
// blocks contribute their text payloads; display-only reasoning never does.
func serializeTranscript(messages []model.Message) (systemPrompt, prompt string) {
	var systems []string
	var turns []string
	for _, m := range messages {
		role := strings.TrimSpace(m.Role)
		text := strings.TrimSpace(m.Content)
		if len(m.Blocks) > 0 && text == "" {
			var parts []string
			for _, raw := range m.Blocks {
				var probe struct {
					Type string `json:"type"`
					Text string `json:"text"`
				}
				if json.Unmarshal(raw, &probe) == nil && probe.Text != "" {
					if probe.Type == "" || probe.Type == "text" {
						parts = append(parts, probe.Text)
					}
				}
			}
			text = strings.TrimSpace(strings.Join(parts, "\n"))
		}
		if text == "" {
			continue
		}
		if role == "system" {
			systems = append(systems, text)
			continue
		}
		if role == "" {
			role = "user"
		}
		turns = append(turns, role+": "+text)
	}
	return strings.Join(systems, "\n\n"), strings.Join(turns, "\n\n")
}

// resolveACPImages materializes image parts from the final user turn into
// temporary files for acp-stdio transports. It returns nil without touching
// the media store for CLI transports (which do not forward images) or when
// the turn carries none. Images with no media source fail closed so user data
// is never silently dropped. Cleanup deletes every file it created and is
// safe to defer unconditionally.
func resolveACPImages(messages []model.Message, media model.MediaSource, forward bool) ([]string, func(), error) {
	noop := func() {}
	if !forward {
		return nil, noop, nil
	}
	ids := finalUserImageIDs(messages)
	if len(ids) == 0 {
		return nil, noop, nil
	}
	if media == nil {
		return nil, noop, fmt.Errorf("image parts have no media source")
	}
	var paths []string
	cleanup := func() {
		for _, p := range paths {
			_ = os.Remove(p)
		}
	}
	fail := func(err error) ([]string, func(), error) {
		cleanup()
		paths = nil
		return nil, func() {}, err
	}
	for _, id := range ids {
		data, mime, err := media.MediaBytes(id)
		if err != nil {
			return fail(err)
		}
		f, err := os.CreateTemp("", "sasmita-acp-image-*"+acpImageExt(mime))
		if err != nil {
			return fail(err)
		}
		path := f.Name()
		if _, err := f.Write(data); err != nil {
			_ = f.Close()
			_ = os.Remove(path)
			return fail(err)
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(path)
			return fail(err)
		}
		paths = append(paths, path)
	}
	return paths, cleanup, nil
}

// finalUserImageIDs returns the media IDs of image blocks on the final user
// turn, in block order. Only the latest user message is forwarded: earlier
// turns are already part of the transcript history the agent has seen.
func finalUserImageIDs(messages []model.Message) []string {
	for i := len(messages) - 1; i >= 0; i-- {
		role := strings.TrimSpace(messages[i].Role)
		if role == "" {
			role = "user"
		}
		if role != "user" {
			continue
		}
		var ids []string
		for _, raw := range messages[i].Blocks {
			var probe struct {
				Type    string `json:"type"`
				MediaID string `json:"mediaId"`
			}
			if json.Unmarshal(raw, &probe) != nil {
				continue
			}
			if strings.TrimSpace(probe.Type) == "image" && strings.TrimSpace(probe.MediaID) != "" {
				ids = append(ids, strings.TrimSpace(probe.MediaID))
			}
		}
		return ids
	}
	return nil
}

// acpImageExt maps an image MIME type to a temp-file extension so external
// agents can sniff the format. Unknown types get a neutral extension.
func acpImageExt(mime string) string {
	switch strings.ToLower(strings.TrimSpace(mime)) {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	default:
		return ".bin"
	}
}

// effectiveModel returns the model ID to forward, or "" to omit it. Synthetic
// placeholders (gpt-test, default) are never forwarded to CLI flags or
// session/set_model; only explicit profile/listed models pass through.
func effectiveModel(requestModel, profileModel string) string {
	if id := strings.TrimSpace(requestModel); id != "" && !syntheticModelIDs[id] {
		return id
	}
	if id := strings.TrimSpace(profileModel); id != "" && !syntheticModelIDs[id] {
		return id
	}
	return ""
}

// acpToolID prefixes an external-agent tool name so policy and the approval
// card route it without consulting Sasmita's built-in tool registry. Names
// are trimmed; an empty name still carries the prefix so the "acp:" routing
// marker is never lost.
func acpToolID(name string) string {
	name = strings.TrimSpace(name)
	if strings.HasPrefix(name, "acp:") {
		return name
	}
	return "acp:" + name
}

// approvalDecisionOf maps the broker's neutral verdict to the wire decision.
// Only an explicit allow proceeds, and only once: ACP tools never receive an
// always/grant decision in v1.
func approvalDecisionOf(verdict model.ApprovalVerdict) omniflowacp.ApprovalDecision {
	if verdict.Allowed {
		return omniflowacp.ApprovalAllowOnce
	}
	return omniflowacp.ApprovalDeny
}

// metadataRef returns the first non-empty session-metadata value among keys.
func metadataRef(meta map[string]string, keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(meta[k]); v != "" {
			return v
		}
	}
	return ""
}

// eventContinuation carries provider-supplied continuation hints parsed from
// an ACP event's Raw payload (finding 3). All fields stay zero when the
// transport supplies none — the honest "provider guarantees nothing" case.
type eventContinuation struct {
	ref    string
	cursor string
	seq    int64
	hasSeq bool
}

func parseEventContinuation(raw json.RawMessage) eventContinuation {
	if len(raw) == 0 {
		return eventContinuation{}
	}
	var probe struct {
		ContinuationRef string `json:"continuationRef"`
		ContinuationAlt string `json:"continuation_ref"`
		Cursor          string `json:"cursor"`
		Seq             *int64 `json:"seq"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		return eventContinuation{}
	}
	out := eventContinuation{ref: strings.TrimSpace(probe.ContinuationRef), cursor: strings.TrimSpace(probe.Cursor)}
	if out.ref == "" {
		out.ref = strings.TrimSpace(probe.ContinuationAlt)
	}
	if probe.Seq != nil {
		out.seq = *probe.Seq
		out.hasSeq = true
	}
	return out
}

// Resolve returns the omniflow adapter for a profile: a generic stdio wrapper
// around acpCommand when supplied, else the named adapter from the default
// registry. Names are matched case-insensitively by the registry.
func Resolve(acpAdapter, acpCommand string) (omniflowacp.Adapter, string, error) {
	if cmd := strings.TrimSpace(acpCommand); cmd != "" {
		fields := strings.Fields(cmd)
		binary := fields[0]
		var args []string
		if len(fields) > 1 {
			args = fields[1:]
		}
		name := strings.TrimSpace(acpAdapter)
		if name == "" {
			name = "custom"
		}
		ensureLoginPATH()
		return adapters.NewGenericACPAdapter(name, binary, args...), name, nil
	}
	name := strings.TrimSpace(acpAdapter)
	if name == "" {
		return nil, "", fmt.Errorf("%w: set an adapter name or a custom command", ErrACPAdapterUnknown)
	}
	ensureLoginPATH()
	got, err := adapters.DefaultRegistry().Get(name)
	if err != nil {
		return nil, "", fmt.Errorf("%w: %q", ErrACPAdapterUnknown, name)
	}
	return got, got.Name(), nil
}

// New builds the application adapter from profile fields.
func New(acpAdapter, acpCommand, acpModel string) (Adapter, error) {
	inner, _, err := Resolve(acpAdapter, acpCommand)
	if err != nil {
		return Adapter{}, err
	}
	return Adapter{Inner: inner, ModelID: strings.TrimSpace(acpModel)}, nil
}

// NewWithInner injects an already-constructed omniflow adapter (tests).
func NewWithInner(inner omniflowacp.Adapter, acpModel string) Adapter {
	return Adapter{Inner: inner, ModelID: strings.TrimSpace(acpModel)}
}

// EnsureLoginPATH augments PATH from the user's login shell (see
// ensureLoginPATH). Exported so connection settings can resolve agent
// binaries the same way adapter resolution does.
func EnsureLoginPATH() { ensureLoginPATH() }

var loginPATHOnce sync.Once

// ensureLoginPATH augments exec PATH with the user's login-shell PATH on macOS
// GUI launches, where Homebrew/npm/mise/user-local bins are otherwise missing.
// It runs at most once per process and never fails the adapter: PATH is left
// untouched when the shell probe fails.
func ensureLoginPATH() {
	if runtime.GOOS != "darwin" {
		return
	}
	loginPATHOnce.Do(func() {
		probe := exec.Command("zsh", "-lic", "echo -n $PATH")
		out, err := probe.Output()
		if err != nil || len(out) == 0 {
			probe = exec.Command("bash", "-lc", "echo -n $PATH")
			out, err = probe.Output()
			if err != nil || len(out) == 0 {
				return
			}
		}
		shellPATH := strings.TrimSpace(string(out))
		if shellPATH == "" {
			return
		}
		current := os.Getenv("PATH")
		augmented := shellPATH
		if current != "" {
			seen := make(map[string]bool)
			for _, p := range strings.Split(shellPATH, ":") {
				seen[p] = true
			}
			for _, p := range strings.Split(current, ":") {
				if p == "" || seen[p] {
					continue
				}
				augmented += ":" + p
				seen[p] = true
			}
		}
		_ = os.Setenv("PATH", augmented)
	})
}
