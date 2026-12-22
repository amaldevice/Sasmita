package appsvc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/genui"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/tools"
)

// eventStream is a bounded channel for UI delivery. Coalescable events are
// dropped under backpressure; terminal and approval events block instead so
// they are never lost for a consumer that is still reading (TAD §14.3).
type eventStream struct {
	ch        chan domain.RunEvent
	done      chan struct{}
	closeOnce sync.Once
	doneOnce  sync.Once
}

func newEventStream(size int) *eventStream {
	return &eventStream{ch: make(chan domain.RunEvent, size), done: make(chan struct{})}
}

func (s *eventStream) send(ev domain.RunEvent, important, terminal bool) bool {
	if important {
		select {
		case s.ch <- ev:
			if terminal {
				s.closeOnce.Do(func() { close(s.ch) })
			}
			return true
		case <-s.done:
			return false
		}
	}
	select {
	case s.ch <- ev:
		return true
	default:
		return false
	}
}

func (s *eventStream) abort() {
	s.doneOnce.Do(func() { close(s.done) })
}

// close closes the event channel exactly once without appending a new event.
// It is used when the run already reached a terminal state (e.g. interrupted
// by startup recovery): the stream must close so the UI stops waiting, but no
// extra terminal event is written (#272).
func (s *eventStream) close() {
	s.closeOnce.Do(func() { close(s.ch) })
}

// RunHandle is the typed stream handle returned by StartRun/ResumeRun.
type RunHandle struct {
	RunID          string
	ConversationID string
	stream         *eventStream
}

func (h *RunHandle) Events() <-chan domain.RunEvent { return h.stream.ch }

// Abort releases the sender when the UI stops reading; terminal state is still
// persisted in the run record and recoverable via GetRunSnapshot.
func (h *RunHandle) Abort() { h.stream.abort() }

func envelope() domain.Envelope { return domain.Envelope{Version: domain.RunEventSchemaVersion} }

// maxTurnsForMode resolves a Mode's Turn budget (#231). The web-search
// budget is unrelated and lives in the websearch tool. Zero (a Mode record
// predating the field) inherits DefaultMaxTurns.
func maxTurnsForMode(mode modes.Mode) int {
	if mode.MaxTurns > 0 {
		return mode.MaxTurns
	}
	return modes.DefaultMaxTurns
}

// StartRun persists the run record and user message first, then returns a
// handle whose event channel carries the versioned RunEvent stream.
func (s *Service) StartRun(ctx context.Context, req domain.StartRunRequest) (*RunHandle, error) {
	return s.start(ctx, req, "", nil)
}

// ResumeRun starts a new attempt tied to an interrupted run. The original user
// turn stays canonical; the new run reuses it as active context (TAD §8.3).
func (s *Service) ResumeRun(ctx context.Context, originalRunID string) (*RunHandle, error) {
	original, err := s.store.GetRun(ctx, originalRunID)
	if err != nil {
		return nil, err
	}
	if original.Status != domain.RunInterrupted {
		return nil, domain.ErrIllegalTransition
	}
	messages, err := s.store.ListMessages(ctx, original.ConversationID, 0)
	if err != nil {
		return nil, err
	}
	// Reconstruct the original user prompt (finding 4): the latest user
	// turns after a committed tool turn are tool_result (and context_note)
	// turns, whose Text() is empty. Scan back to the latest user turn that
	// actually carries prompt text.
	text := ""
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Role == domain.RoleUser && strings.TrimSpace(messages[i].Text()) != "" {
			text = messages[i].Text()
			break
		}
	}
	if strings.TrimSpace(text) == "" {
		return nil, domain.ErrInvalidArgument
	}
	// ACP gate (#232): resume only with a proven native continuation. A
	// session ID alone, a transport reconnect, or an absent guarantee means
	// the run stays interrupted — no Turn replay, no Continue.
	var continuation *model.ACPContinuationRequest
	if s.effectiveKind(ctx, original).IsACP() {
		provider, _, err := s.providerForRun(ctx, original.ProviderID)
		if err != nil {
			return nil, domain.ErrACPNotContinuable
		}
		cont, ok := s.acpContinuationFor(ctx, original, provider)
		if !ok {
			return nil, domain.ErrACPNotContinuable
		}
		continuation = cont
	}
	return s.start(ctx, domain.StartRunRequest{
		ConversationID: original.ConversationID,
		Text:           text,
		ModelRef:       original.ModelRef,
		ModeID:         original.ModeID,
		ProviderID:     original.ProviderID,
		Attachments:    original.Attachments,
	}, original.ID, continuation)
}

// effectiveKind reports a run's provider kind: the persisted kind first,
// falling back to resolving the provider (pre-#232 rows).
func (s *Service) effectiveKind(ctx context.Context, run *domain.Run) domain.ProviderKind {
	if run.ProviderKind != "" {
		return domain.ProviderKind(run.ProviderKind)
	}
	if _, kind, err := s.providerForRun(ctx, run.ProviderID); err == nil {
		return kind
	}
	return ""
}

// acpContinuationFor proves continuation for one ACP run: explicit provider
// guarantee (all four contract terms) plus a separate ACP checkpoint with a
// stable session and opaque continuation reference (#232).
func (s *Service) acpContinuationFor(ctx context.Context, run *domain.Run, provider model.ModelProvider) (*model.ACPContinuationRequest, bool) {
	cp, ok := provider.(model.ACPContinuationProvider)
	if !ok || !cp.ACPContinuationGuarantee().Valid() {
		return nil, false
	}
	rootID := run.ID
	if run.OriginalRunID != "" {
		rootID = run.OriginalRunID
	}
	ck, err := s.loadACPCheckpoint(ctx, rootID)
	// Finding 3: a continuation ref equal to the session ID is the session
	// ID conflated with a proof — never sufficient evidence to resume.
	if err != nil || ck == nil || ck.ProviderSessionID == "" || ck.ContinuationRef == "" ||
		ck.ContinuationRef == ck.ProviderSessionID {
		return nil, false
	}
	switch ck.StreamStatus {
	case domain.ACPStreamCompleted, domain.ACPStreamFailed:
		return nil, false
	}
	return &model.ACPContinuationRequest{
		ProviderSessionID: ck.ProviderSessionID,
		ContinuationRef:   ck.ContinuationRef,
		Cursor:            ck.LastCursor,
		AttemptID:         run.ID,
	}, true
}

func (s *Service) loadACPCheckpoint(ctx context.Context, rootID string) (*domain.ACPCheckpoint, error) {
	raw, ok, err := s.store.LoadCheckpoint(ctx, domain.ACPCheckpointKey(rootID))
	if err != nil || !ok {
		return nil, err
	}
	var ck domain.ACPCheckpoint
	if err := json.Unmarshal(raw, &ck); err != nil || ck.Version != domain.ACPCheckpointVersion {
		return nil, domain.ErrACPNotContinuable
	}
	return &ck, nil
}

// enrichRun fills ProviderKind/Continuable for UI surfaces (#232/#233):
// native interrupted runs are continuable; ACP runs only with proof.
func (s *Service) enrichRun(ctx context.Context, run *domain.Run) {
	if run.ProviderKind == "" {
		if kind := s.effectiveKind(ctx, run); kind != "" {
			run.ProviderKind = string(kind)
		}
	}
	run.Continuable = false
	if run.Status != domain.RunInterrupted {
		return
	}
	if !domain.ProviderKind(run.ProviderKind).IsACP() {
		run.Continuable = true
		return
	}
	provider, _, err := s.providerForRun(ctx, run.ProviderID)
	if err != nil {
		return
	}
	_, run.Continuable = s.acpContinuationFor(ctx, run, provider)
}

// lastRunUnresumableACP reports whether the conversation's most recent run
// is an interrupted ACP run without proven continuation (#232).
func (s *Service) lastRunUnresumableACP(ctx context.Context, conversationID string) bool {
	runs, err := s.store.ListRuns(ctx, conversationID)
	if err != nil || len(runs) == 0 {
		return false
	}
	last := runs[len(runs)-1]
	if last.Status != domain.RunInterrupted {
		return false
	}
	s.enrichRun(ctx, &last)
	return domain.ProviderKind(last.ProviderKind).IsACP() && !last.Continuable
}

// providerForRun resolves the adapter and wire kind for one run. An empty
// profile ID keeps the shell's single configured adapter.
func (s *Service) providerForRun(ctx context.Context, providerID string) (model.ModelProvider, domain.ProviderKind, error) {
	if providerID == "" {
		return s.cfg.Provider, s.providerKind, nil
	}
	if s.providerFor == nil {
		return nil, "", ErrProviderUnavailable
	}
	provider, err := s.providerFor(ctx, providerID)
	if err != nil {
		return nil, "", err
	}
	var kind domain.ProviderKind
	if aware, ok := provider.(model.ProviderKindAware); ok {
		kind = domain.ProviderKind(aware.ProviderKind())
	}
	return provider, kind, nil
}

// gateMedia checks every media part against the selected model before a run is
// stored or a provider is called. An unsupported modality refuses the send with
// a typed error; unknown support proceeds and the UI shows a non-blocking
// notice (ticket #68).
func (s *Service) gateMedia(modelRef string, parts []domain.ContentPart) error {
	caps := s.capabilitiesFor(modelRef)
	var modalities []string
	seen := make(map[string]bool)
	for _, part := range parts {
		var state model.CapabilityState
		switch part.Type {
		case "image":
			state = caps.Vision
		case "audio":
			state = caps.AudioInput
		case "video":
			state = caps.VideoInput
		default:
			continue
		}
		if state == model.CapabilityUnsupported && !seen[part.Type] {
			seen[part.Type] = true
			modalities = append(modalities, part.Type)
		}
	}
	if len(modalities) == 0 {
		return nil
	}
	return &domain.UnsupportedMediaError{ModelRef: modelRef, Modalities: modalities}
}

func (s *Service) start(ctx context.Context, req domain.StartRunRequest, originalRunID string, continuation *model.ACPContinuationRequest) (*RunHandle, error) {
	if strings.TrimSpace(req.Text) == "" {
		return nil, domain.ErrInvalidArgument
	}
	provider, kind, err := s.providerForRun(ctx, req.ProviderID)
	if err != nil {
		return nil, err
	}
	// Media sent to a non-loopback profile leaves the Mac. Resolve the label
	// now so the run records it before any provider request (TAD §15).
	egressProvider := ""
	if len(req.MediaIDs) > 0 {
		egressProvider = s.remoteProviderLabel(ctx, req.ProviderID)
	}
	conv, err := s.store.GetConversation(ctx, req.ConversationID)
	if err != nil {
		return nil, err
	}
	modelRef := req.ModelRef
	if modelRef == "" {
		modelRef = s.cfg.DefaultModel
	}
	modeID := req.ModeID
	if modeID == "" {
		modeID = defaultMode
	}
	mode, err := s.selectMode(ctx, modeID)
	if err != nil {
		return nil, err
	}
	now := s.cfg.Now()
	run := &domain.Run{
		ID:             s.cfg.NewID(),
		ConversationID: req.ConversationID,
		Status:         domain.RunQueued,
		ModelRef:       modelRef,
		ModeID:         modeID,
		ProviderID:     req.ProviderID,
		ProviderKind:   string(kind),
		Attachments:    append([]string(nil), req.Attachments...),
		StartedAt:      now,
		OriginalRunID:  originalRunID,
	}
	content := domain.TextContent(req.Text)
	// Imported images are referenced by ID. Resolve each one now so an unknown
	// or foreign media ID fails before the run and user message are stored.
	for _, mediaID := range req.MediaIDs {
		if s.cfg.Media == nil {
			return nil, domain.ErrNotFound
		}
		item, err := s.cfg.Media.Get(ctx, mediaID)
		if err != nil {
			return nil, err
		}
		if item.ConversationID != req.ConversationID {
			return nil, domain.ErrInvalidArgument
		}
		content = append(content, item.ContentPart())
	}
	// The send gate runs after media resolution but before anything is stored
	// and before the first provider request (ticket #68).
	if err := s.gateMedia(modelRef, content); err != nil {
		return nil, err
	}
	// Dynamic information is a tail context note on the new user turn, never
	// part of the static system instruction (ADR-0001). It carries only deltas
	// since the previous note (GLOSSARY "context note"). The project brief
	// rides its own part so legacy note assertions stay byte-identical.
	var notes []string
	if s.cfg.NoteSource != nil {
		in := s.cfg.NoteSource()
		// Project brief rides the same delta path: instructions plus the
		// reference-document list, refreshed only when they change.
		in.Project = s.projectNoteLines(ctx, conv.ProjectID)
		// Skills ride alongside: the light catalog plus active
		// <skill_content> blocks (user "/" picks union mode skills).
		in.Skills = s.skillNoteLines(ctx, conv.ProjectID, mode.SkillIDs, req.SkillIDs)
		if note := strings.TrimSpace(s.notes.Next(req.ConversationID, now, in)); note != "" {
			notes = append(notes, note)
		}
	} else {
		if s.cfg.ContextNote != nil {
			if note := strings.TrimSpace(s.notes.Observe(req.ConversationID, now, s.cfg.ContextNote())); note != "" {
				notes = append(notes, note)
			}
		}
		// The brief joins the note dateless: a project conversation without
		// other dynamic info keeps the golden wire prefix stable.
		if proj := s.notes.ProjectDelta(req.ConversationID, s.projectNoteLines(ctx, conv.ProjectID)); proj != "" {
			notes = append(notes, proj)
		}
	}
	// A new user message after an unresumable ACP turn starts a NEW run
	// (#232): it carries a concise uncertainty note; raw ACP events are
	// never replayed as native tool calls/results.
	if originalRunID == "" && s.lastRunUnresumableACP(ctx, req.ConversationID) {
		notes = append(notes, domain.ACPUncertaintyNote)
	}
	for _, note := range notes {
		content = append(content, domain.ContentPart{Type: "context_note", Text: note})
	}
	userMessage := &domain.Message{
		ID:             s.cfg.NewID(),
		ConversationID: req.ConversationID,
		Role:           domain.RoleUser,
		Content:        content,
		CreatedAt:      now,
	}
	if originalRunID != "" {
		if err := s.store.StartRetryTx(ctx, run, now); err != nil {
			return nil, err
		}
	} else if err := s.store.StartRunTx(ctx, run, userMessage, now); err != nil {
		return nil, err
	}

	// The first turn replaces a localized placeholder title with one derived
	// from the user's message (ticket #138). This is a local rename through the
	// canonical path; a failed write must never fail the turn.
	if domain.IsPlaceholderConversationTitle(conv.Title) {
		if title := domain.DeriveConversationTitle(req.Text); title != "" {
			_ = s.store.RenameConversation(ctx, conv.ID, title, now)
		}
	}

	stream := newEventStream(128)
	if err := s.emit(ctx, stream, run.ID, domain.EventRunQueued,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunQueued)}); err != nil {
		return nil, err
	}
	if egressProvider != "" {
		if err := s.emit(ctx, stream, run.ID, domain.EventRunEgress,
			domain.EgressPayload{Envelope: envelope(), Provider: egressProvider}); err != nil {
			return nil, err
		}
	}

	// A disconnected frontend must not kill an in-flight run; CancelRun is the
	// explicit cancellation path from UI to provider (TAD §14.3).
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	handle := &RunHandle{RunID: run.ID, ConversationID: run.ConversationID, stream: stream}
	s.runtime.Register(run.ID, cancel, func(eventType string, payload json.RawMessage, important bool) error {
		return s.emitRaw(context.WithoutCancel(ctx), stream, run.ID, eventType, payload, important)
	})
	go s.execute(runCtx, run, stream, cancel, provider, kind, continuation)
	return handle, nil
}

// CancelRun cancels the provider context for an in-flight run. The run reaches
// its cancelled terminal state asynchronously; drain Events or read the
// snapshot to observe it.
func (s *Service) CancelRun(ctx context.Context, runID string) error {
	if err := s.runtime.Cancel(runID); err == nil {
		return s.supersedePendingApprovals(ctx, runID)
	} else if !errors.Is(err, domain.ErrNotFound) {
		return err
	}
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	if run.Status.Terminal() || run.Status == domain.RunInterrupted {
		return domain.ErrTerminalRun
	}
	return domain.ErrNotFound
}

// supersedePendingApprovals retires every card still waiting for a cancelled
// run. The wait is over and no waiter can answer it, so a pending row would
// otherwise hydrate a stale approval card after a reload.
func (s *Service) supersedePendingApprovals(ctx context.Context, runID string) error {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return err
	}
	// An approval row is keyed by the run's stable checkpoint ID, which is the
	// original run for a continued attempt.
	checkpointID := runID
	if run.OriginalRunID != "" {
		checkpointID = run.OriginalRunID
	}
	approvals, err := s.store.ListApprovals(ctx, run.ConversationID)
	if err != nil {
		return err
	}
	for _, a := range approvals {
		if a.RunID != checkpointID || a.Status != domain.ApprovalPending {
			continue
		}
		if err := s.store.SupersedeApproval(ctx, a.ID); err != nil &&
			!errors.Is(err, domain.ErrIllegalApprovalTransition) && !errors.Is(err, domain.ErrNotFound) {
			return err
		}
	}
	return nil
}

// MarkAwaitingApproval represents a sensitive-tool wait in run state. It does
// not decide policy: the approval engine (ticket #23) decides when to call it.
func (s *Service) MarkAwaitingApproval(ctx context.Context, runID, message string) error {
	if err := s.store.UpdateRunStatus(ctx, runID, domain.RunAwaitingApproval, nil); err != nil {
		return err
	}
	raw, err := json.Marshal(domain.ApprovalPayload{
		Envelope: envelope(), Status: string(domain.RunAwaitingApproval), Message: message,
	})
	if err != nil {
		return err
	}
	return s.runtime.Emit(runID, domain.EventApprovalRequired, raw, true)
}

// RecoverStaleRuns is called at startup: every run still active in the database
// belonged to a process that is gone, so it becomes interrupted. The event is
// appended with the next monotonic seq, keeping terminal events intact.
func (s *Service) RecoverStaleRuns(ctx context.Context) ([]domain.Run, error) {
	runs, err := s.store.ListActiveRuns(ctx)
	if err != nil {
		return nil, err
	}
	recovered := make([]domain.Run, 0, len(runs))
	for _, run := range runs {
		now := s.cfg.Now()
		if err := s.store.UpdateRunStatus(ctx, run.ID, domain.RunInterrupted, &now); err != nil {
			if errors.Is(err, domain.ErrTerminalRun) || errors.Is(err, domain.ErrNotFound) {
				continue
			}
			return nil, err
		}
		_ = s.runtime.Cancel(run.ID)
		// A stale run owned by a long-form task pauses that task and returns its
		// drafting section to queued in one transaction; finished sections stay
		// committed (#86). A task already settled by another path is skipped.
		task, err := s.store.FindGenerationTaskByRun(ctx, run.ID)
		if err != nil {
			return nil, err
		}
		if task != nil {
			if err := s.store.SettleGenerationTask(ctx, task.ID, task.Status, domain.GenerationPaused, run.ID, now); err != nil {
				if !errors.Is(err, domain.ErrIllegalTransition) && !errors.Is(err, domain.ErrNotFound) {
					return nil, err
				}
			}
		}
		// ACP recovery (#232): observed external steps without a proven
		// result become outcome_unknown in the separate ACP checkpoint —
		// never a synthetic native tool_result, never a replay.
		s.markACPInterrupted(ctx, run)
		raw, err := json.Marshal(domain.StatusPayload{
			Envelope: envelope(), Status: string(domain.RunInterrupted),
		})
		if err != nil {
			return nil, err
		}
		if _, err := s.store.AppendRunEvent(ctx, run.ID, domain.EventRunInterrupted, raw); err != nil {
			return nil, err
		}
		run.Status, run.FinishedAt = domain.RunInterrupted, &now
		recovered = append(recovered, run)
	}
	return recovered, nil
}

// markACPInterrupted folds a stale ACP run's checkpoint to interrupted with
// every unproven observation outcome_unknown. Native runs are untouched.
func (s *Service) markACPInterrupted(ctx context.Context, run domain.Run) {
	rootID := run.ID
	if run.OriginalRunID != "" {
		rootID = run.OriginalRunID
	}
	ck, err := s.loadACPCheckpoint(ctx, rootID)
	if err != nil || ck == nil {
		return
	}
	if !domain.ProviderKind(run.ProviderKind).IsACP() && !s.effectiveKind(ctx, &run).IsACP() {
		return
	}
	for i := range ck.Observations {
		if ck.Observations[i].Outcome == "" {
			ck.Observations[i].Outcome = domain.ACPOutcomeUnknown
		}
	}
	ck.StreamStatus = domain.ACPStreamInterrupted
	ck.UpdatedAt = s.cfg.Now()
	if raw, err := json.Marshal(ck); err == nil {
		_ = s.store.SaveCheckpoint(ctx, domain.ACPCheckpointKey(rootID), raw)
	}
}

func (s *Service) emit(ctx context.Context, stream *eventStream, runID, eventType string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	return s.emitRaw(ctx, stream, runID, eventType, raw, domain.IsImportantEvent(eventType))
}

func (s *Service) emitRaw(ctx context.Context, stream *eventStream, runID, eventType string, payload json.RawMessage, important bool) error {
	ev, err := s.store.AppendRunEvent(ctx, runID, eventType, payload)
	if err != nil {
		return err
	}
	stream.send(ev, important, false)
	return nil
}

// emitTerminal persists and delivers the final event without blocking on ctx.
// A terminal event is never dropped for ordinary stream pressure.
func (s *Service) emitTerminal(ctx context.Context, stream *eventStream, runID, eventType string, payload any) {
	raw, _ := json.Marshal(payload)
	ev, err := s.store.AppendRunEvent(ctx, runID, eventType, raw)
	if err != nil {
		// The authoritative terminal state lives in the runs row; still emit
		// an event so the UI can close the stream.
		ev = domain.RunEvent{RunID: runID, Type: eventType, Payload: raw}
	}
	stream.send(ev, true, true)
}

func (s *Service) execute(ctx context.Context, run *domain.Run, stream *eventStream, cancel context.CancelFunc, provider model.ModelProvider, kind domain.ProviderKind, continuation *model.ACPContinuationRequest) {
	defer cancel()
	defer s.runtime.Finish(run.ID)
	// The per-run in-memory table database dies with the run; source files are
	// never touched (ticket #74).
	defer s.tables.Close(run.ID)
	persistCtx := context.WithoutCancel(ctx)

	if err := s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunPreparing, nil); err != nil {
		s.fail(ctx, persistCtx, run, stream, err)
		return
	}
	s.emit(persistCtx, stream, run.ID, domain.EventRunPreparing,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunPreparing)})
	if err := s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunRunning, nil); err != nil {
		s.fail(ctx, persistCtx, run, stream, err)
		return
	}
	s.emit(persistCtx, stream, run.ID, domain.EventRunStarted,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunRunning)})
	s.emit(persistCtx, stream, run.ID, domain.EventModelRequestStarted, envelope())

	// Active context is a derived view of canonical history: Mode instructions,
	// provider filtering and compaction never rewrite stored messages. The agent
	// builds each request from this view plus appended tool pairs.
	_, view, err := s.activeContext(persistCtx, run.ConversationID, run.ModeID, kind)
	if err != nil {
		s.fail(ctx, persistCtx, run, stream, err)
		return
	}
	// A user Mode carries an explicit tool set and workspace scope. Resolved
	// here so every tool call in this run is gated by the same snapshot.
	activeMode, err := s.selectMode(persistCtx, run.ModeID)
	if err != nil {
		s.fail(ctx, persistCtx, run, stream, err)
		return
	}
	enforceToolset := !activeMode.BuiltIn
	allowedToolIDs := append([]string(nil), activeMode.ToolsetIDs...)
	// Approval scope and the checkpoint ID come from the stored run: a resumed
	// attempt reuses the original run's approval decisions and checkpoint.
	conv, err := s.store.GetConversation(persistCtx, run.ConversationID)
	if err != nil {
		s.fail(ctx, persistCtx, run, stream, err)
		return
	}
	// Folder access comes from the conversation's project, never from a
	// service-wide setting. A conversation without a project has no folder at
	// all; only files explicitly attached to this run are readable (story 16).
	roots := make([]string, 0, 1+len(run.Attachments))
	if conv.ProjectID != "" {
		if project, err := s.store.GetProject(persistCtx, conv.ProjectID); err == nil {
			if root := projectRoot(project.RootURI); root != "" {
				roots = append(roots, root)
			}
		}
	}
	attached := append([]string(nil), run.Attachments...)
	roots = append(roots, attached...)
	if !activeMode.BuiltIn {
		// A user Mode's workspace narrows folder access. "none" keeps the
		// run entirely off the filesystem; "attached" keeps only the files
		// picked for this run; "project" keeps the project root as above.
		switch activeMode.Workspace {
		case "none":
			roots = nil
		case "attached":
			roots = append([]string(nil), attached...)
		}
	}
	scope := tools.Scope{
		Roots: roots, Attached: attached, RunID: run.ID, Mode: run.ModeID,
		ProjectID: conv.ProjectID,
	}
	agentCtx := tools.WithScope(ctx, scope)
	checkpointID := run.ID
	if run.OriginalRunID != "" {
		checkpointID = run.OriginalRunID
	}

	var full, pending strings.Builder
	toolPairUsagePersisted := false
	// persistErr records the first canonical-persistence failure (finding 2):
	// the run fails explicitly with it instead of silently losing the turn
	// and continuing from memory. Cancelling ctx stops the loop promptly.
	var persistErr error
	recordPersistErr := func(err error) {
		if persistErr == nil {
			persistErr = err
		}
		cancel()
	}
	var reasoning, pendingReasoning strings.Builder
	var contentBlocks []json.RawMessage
	var uiBlocks []json.RawMessage
	flush := func() {
		if pending.Len() == 0 {
			return
		}
		s.emit(persistCtx, stream, run.ID, domain.EventModelTextDelta,
			domain.TextDeltaPayload{Envelope: envelope(), Text: pending.String()})
		pending.Reset()
	}
	flushReasoning := func() {
		if pendingReasoning.Len() == 0 {
			return
		}
		s.emit(persistCtx, stream, run.ID, domain.EventModelReasoningDelta,
			domain.ReasoningDeltaPayload{Envelope: envelope(), Text: pendingReasoning.String()})
		pendingReasoning.Reset()
	}

	// The app-owned agent owns the tool loop. It appends tool call/result
	// pairs to canonical history through the signals below; the earlier prefix
	// is never rewritten (ADR-0001).
	result, streamErr := s.cfg.Agent.Run(agentCtx, agent.Request{
		ConversationID: run.ConversationID, RunID: run.ID, CheckpointID: checkpointID,
		Mode: run.ModeID, ProjectID: conv.ProjectID, ScopeRoots: roots,
		AllowedToolIDs: allowedToolIDs, EnforceToolset: enforceToolset,
		ModelRef: run.ModelRef, LimitedSupport: s.isLimitedSupport(run.ModelRef),
		MaxTurns: maxTurnsForMode(activeMode),
		History:  view, Provider: provider,
		ProviderKind: string(kind), ACPContinuation: continuation,
	}, func(sig domain.AgentSignal) {
		switch sig.Kind {
		case domain.AgentTextDelta:
			full.WriteString(sig.Text)
			pending.WriteString(sig.Text)
			if pending.Len() >= s.cfg.CoalesceSize {
				flush()
			}
		case domain.AgentReasoningDelta:
			reasoning.WriteString(sig.Text)
			pendingReasoning.WriteString(sig.Text)
			if pendingReasoning.Len() >= s.cfg.CoalesceSize {
				flushReasoning()
			}
		case domain.AgentApprovalRequired:
			s.emitApprovalRequired(persistCtx, stream, run.ID, sig.Approval)
		case domain.AgentApprovalResolved:
			s.resumeFromApproval(persistCtx, stream, run.ID)
		case domain.AgentToolProposed, domain.AgentToolExecuted, domain.AgentToolArtifact,
			domain.AgentToolFailed, domain.AgentToolDenied:
			s.emitToolSignal(persistCtx, stream, run.ID, sig)
		case domain.AgentToolPair:
			if err := s.appendToolPair(persistCtx, run, sig.Tool); err != nil {
				recordPersistErr(err)
				return
			}
			if sig.Tool.Usage != nil {
				toolPairUsagePersisted = true
			}
		case domain.AgentTurnBudgetReached:
			s.emit(persistCtx, stream, run.ID, domain.EventRunTurnBudgetReached,
				domain.TurnBudgetPayload{Envelope: envelope(), MaxTurns: sig.MaxTurns})
		case domain.AgentContextNote:
			if sig.Message != nil {
				note := *sig.Message
				note.RunID = run.ID
				if err := s.store.AddMessage(persistCtx, &note); err != nil {
					// Deterministic note IDs (finding 2): a replayed note
					// that is already stored is a no-op, not a failure.
					if !s.messageStored(persistCtx, run.ConversationID, note.ID) {
						recordPersistErr(fmt.Errorf("persist context note: %w", err))
						return
					}
				}
			}
		case domain.AgentArtifactRejected:
			s.emitArtifactRejected(persistCtx, stream, run.ID, sig.ArtifactRejection)
		case domain.AgentUIBlock:
			s.emitUIBlock(persistCtx, stream, run.ID, sig.UI)
			if sig.UI != nil && len(sig.UI.Spec) > 0 {
				uiBlocks = append(uiBlocks, uiBlockContent(*sig.UI))
			}
		}
	})
	flush()
	flushReasoning()
	if persistErr != nil {
		// Finding 2: a lost canonical commit fails the run visibly. The
		// loop was cancelled above, so no further tools ran from memory.
		s.fail(ctx, persistCtx, run, stream, persistErr)
		return
	}
	if result.Text != "" && full.Len() == 0 {
		full.WriteString(result.Text)
		s.emit(persistCtx, stream, run.ID, domain.EventModelTextDelta,
			domain.TextDeltaPayload{Envelope: envelope(), Text: result.Text})
	}
	if reasoning.Len() == 0 && result.Reasoning != "" {
		reasoning.WriteString(result.Reasoning)
	}
	if result.Usage != nil {
		s.emit(persistCtx, stream, run.ID, domain.EventModelUsage,
			domain.UsagePayload{Envelope: envelope(), Usage: toDomainUsage(*result.Usage, result.TTFTMS, result.GenerationMS)})
	}
	contentBlocks = append(result.Blocks, uiBlocks...)

	if full.Len() > 0 || len(contentBlocks) > 0 {
		s.persistAssistant(persistCtx, run, full.String(), reasoning.String(), contentBlocks)
	}
	// Usage is recorded once per Turn (#228): tool turns were persisted with
	// their atomic commit, so only the final turn's own usage remains. Runs
	// without any per-turn usage keep the legacy aggregate row.
	if toolPairUsagePersisted {
		s.persistUsage(persistCtx, run, result.LastTurnUsage, result.TTFTMS, result.GenerationMS)
	} else {
		s.persistUsage(persistCtx, run, result.Usage, result.TTFTMS, result.GenerationMS)
	}

	if ctx.Err() != nil || errors.Is(streamErr, context.Canceled) {
		// running -> cancelling -> cancelled (TAD §8.3). Each step is persisted.
		_ = s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunCancelling, nil)
		s.emit(persistCtx, stream, run.ID, domain.EventRunCancelling,
			domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCancelling)})
		now := s.cfg.Now()
		_ = s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunCancelled, &now)
		s.deleteCheckpointForRun(persistCtx, run)
		s.emitTerminal(persistCtx, stream, run.ID, domain.EventRunCancelled,
			domain.ErrorPayload{Envelope: envelope(), Message: "run cancelled"})
		return
	}
	if streamErr != nil {
		s.fail(ctx, persistCtx, run, stream, streamErr)
		return
	}

	// Compaction is the only allowed prefix reset; it happens at a safe
	// boundary after the assistant turn is persisted (ADR-0001, TAD §11.5).
	s.maybeCompact(persistCtx, stream, run, provider, kind)

	now := s.cfg.Now()
	_ = s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunCompleted, &now)
	s.deleteCheckpointForRun(persistCtx, run)
	s.emitTerminal(persistCtx, stream, run.ID, domain.EventRunCompleted,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
}

func (s *Service) fail(ctx, persistCtx context.Context, run *domain.Run, stream *eventStream, cause error) {
	now := s.cfg.Now()
	_ = s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunFailed, &now)
	s.deleteCheckpointForRun(persistCtx, run)
	s.emitTerminal(persistCtx, stream, run.ID, domain.EventRunFailed,
		domain.ErrorPayload{Envelope: envelope(), Message: cause.Error()})
}

func (s *Service) persistAssistant(ctx context.Context, run *domain.Run, text, reasoning string, blocks []json.RawMessage) {
	parts := make([]domain.ContentPart, 0, len(blocks)+2)
	if reasoning != "" {
		// Display-only Reasoning Trace: no Raw block, so no adapter can ever
		// replay it as prompt text (ticket #146).
		parts = append(parts, domain.ContentPart{Type: domain.PartReasoning, Text: reasoning})
	}
	hasText := false
	for _, raw := range blocks {
		var probe struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			Thinking string `json:"thinking"`
		}
		if json.Unmarshal(raw, &probe) != nil {
			continue
		}
		part := domain.ContentPart{Type: probe.Type, Raw: append(json.RawMessage(nil), raw...)}
		switch probe.Type {
		case "text":
			part.Text, hasText = probe.Text, true
		case "thinking":
			part.Text = probe.Thinking
		}
		parts = append(parts, part)
	}
	if !hasText {
		parts = append([]domain.ContentPart{{Type: "text", Text: text}}, parts...)
	}
	message := &domain.Message{
		ID:             s.cfg.NewID(),
		ConversationID: run.ConversationID,
		Role:           domain.RoleAssistant,
		Content:        parts,
		CreatedAt:      s.cfg.Now(),
		RunID:          run.ID,
	}
	_ = s.store.AddMessage(ctx, message)
}

func toDomainUsage(u model.Usage, ttftMS, generationMS int64) domain.Usage {
	return domain.Usage{
		ProviderID:       u.ProviderID,
		ModelID:          u.ModelID,
		InputTokens:      u.InputTokens,
		OutputTokens:     u.OutputTokens,
		CacheReadTokens:  u.CacheReadTokens,
		CacheWriteTokens: u.CacheWriteTokens,
		UncachedTokens:   u.UncachedTokens,
		Estimated:        u.Estimated,
		TTFTMs:           ttftMS,
		GenerationMs:     generationMS,
	}
}

func (s *Service) persistUsage(ctx context.Context, run *domain.Run, u *model.Usage, ttftMS, generationMS int64) {
	if u == nil {
		return
	}
	_ = s.store.AddUsage(ctx, run.ID, toDomainUsage(*u, ttftMS, generationMS))
}

// resumeFromApproval is the single owner of the awaiting_approval -> running
// transition and its run.started event. It runs in the run goroutine right
// after the approval wait ends, so the status change and the resumed tool loop
// cannot race each other. A run that is not waiting (already running, or
// interrupted with no waiter) is left untouched.
func (s *Service) resumeFromApproval(ctx context.Context, stream *eventStream, runID string) {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil || run.Status != domain.RunAwaitingApproval {
		return
	}
	if err := s.store.UpdateRunStatus(ctx, runID, domain.RunRunning, nil); err != nil {
		return
	}
	s.emit(ctx, stream, runID, domain.EventRunStarted,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunRunning)})
}

// emitApprovalRequired persists the waiting state and streams the inline card.
// The exact arguments travel with the card so the UI can echo them back; the
// stored approval remains the source of truth for revalidation at resolve.
func (s *Service) emitApprovalRequired(ctx context.Context, stream *eventStream, runID string, a *domain.Approval) {
	if a == nil {
		return
	}
	if err := s.store.UpdateRunStatus(ctx, runID, domain.RunAwaitingApproval, nil); err != nil {
		return
	}
	raw, err := json.Marshal(domain.ApprovalPayload{
		Envelope: envelope(), ApprovalID: a.ID, CallID: a.CallID, ToolID: a.ToolID,
		Status: string(domain.RunAwaitingApproval), Action: a.Action, Resource: a.Resource,
		Impact: a.Impact, Message: a.Message, Arguments: a.Arguments,
		ArgsHash: a.ArgsHash, PolicyHash: a.PolicyHash,
	})
	if err != nil {
		return
	}
	_ = s.emitRaw(ctx, stream, runID, domain.EventApprovalRequired, raw, true)
}

// emitArtifactRejected surfaces the final validation reason next to the
// artifact. It appends a RunEvent only; canonical history is left untouched.
func (s *Service) emitArtifactRejected(ctx context.Context, stream *eventStream, runID string, rejection *domain.ArtifactRejectionSignal) {
	if rejection == nil {
		return
	}
	_ = s.emit(ctx, stream, runID, domain.EventArtifactRejected, domain.ArtifactRejectionPayload{
		Envelope: envelope(), ArtifactRef: rejection.Ref,
		Reason: rejection.Reason, Attempts: rejection.Attempts,
	})
}

// emitToolSignal turns a domain-level tool step into a versioned RunEvent.
func (s *Service) emitToolSignal(ctx context.Context, stream *eventStream, runID string, sig domain.AgentSignal) {
	eventType := domain.EventToolExecuted
	status := "executed"
	switch sig.Kind {
	case domain.AgentToolProposed:
		eventType, status = domain.EventToolProposed, "proposed"
	case domain.AgentToolArtifact:
		eventType, status = domain.EventToolArtifact, "artifact"
	case domain.AgentToolFailed:
		eventType, status = domain.EventToolFailed, "failed"
	case domain.AgentToolDenied:
		eventType, status = domain.EventToolDenied, "denied"
	}
	if sig.Tool.Stale {
		status = "stale"
	}
	payload := domain.ToolPayload{
		Envelope: envelope(), CallID: sig.Tool.CallID, Name: sig.Tool.Name,
		Risk: sig.Tool.Risk, Input: sig.Tool.Input, Output: sig.Tool.Output,
		Egress: sig.Tool.Egress, Summary: sig.Tool.Summary, ArtifactRef: sig.Tool.ArtifactRef,
		Truncated: sig.Tool.Truncated, Executed: sig.Tool.Executed,
		DurationMS: sig.Tool.DurationMS, Status: status, Error: sig.Tool.Error,
		ProviderSessionID: sig.Tool.ProviderSessionID, AttemptID: sig.Tool.AttemptID,
		Outcome: sig.Tool.Outcome, ObservedAt: sig.Tool.ObservedAt,
		Seq: sig.Tool.Seq, Stale: sig.Tool.Stale,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	_ = s.emitRaw(ctx, stream, runID, eventType, raw, false)
}

// messageStored reports whether a message with this ID is already in the
// conversation's canonical history (deterministic-ID replay check).
func (s *Service) messageStored(ctx context.Context, conversationID, id string) bool {
	msgs, err := s.store.ListMessages(ctx, conversationID, 0)
	if err != nil {
		return false
	}
	for _, m := range msgs {
		if m.ID == id {
			return true
		}
	}
	return false
}

// deleteCheckpointForRun removes the root run's checkpoints at a terminal
// transition (#228, finding 9): the NATIVE checkpoint and the separate ACP
// blob (acp.<rootRunID>). ACP observations stay auditable without the blob —
// every observation was already persisted as a tool.* run event whose
// payload carries session/attempt/outcome/seq and the raw input — so the
// blob holding raw arguments is not retained past terminal. Interrupted
// runs never reach here: RecoverStaleRuns leaves checkpoints in place.
func (s *Service) deleteCheckpointForRun(ctx context.Context, run *domain.Run) {
	checkpointID := run.ID
	if run.OriginalRunID != "" {
		checkpointID = run.OriginalRunID
	}
	_ = s.store.DeleteCheckpoint(ctx, "approval."+checkpointID)
	// Only a genuinely terminal run deletes the ACP blob: a run already
	// recovered to interrupted by a restart (its original process settling
	// late as cancelled) must keep the blob its continuation proof needs.
	if current, err := s.store.GetRun(ctx, run.ID); err == nil && current.Status.Terminal() {
		_ = s.store.DeleteCheckpoint(ctx, domain.ACPCheckpointKey(checkpointID))
	}
}

// appendToolPair atomically stores the assistant tool_use turn, its
// tool_result turn, and that Turn's usage (#228). Canonical history is
// append-only and untouched otherwise.
//
// Finding 2: message IDs are deterministic — derived from the root run plus
// the turn's blocks (which carry the call identity from the checkpoint) —
// so a replayed commit after a crash between emit and checkpoint-clear is
// a conflict-ignore no-op in CommitTurnTx, never a duplicate pair or
// double-counted usage. Commit errors are returned to the caller, which
// fails the run (see persistErr in execute).
func (s *Service) appendToolPair(ctx context.Context, run *domain.Run, activity domain.ToolActivity) error {
	now := s.cfg.Now()
	rootID := run.ID
	if run.OriginalRunID != "" {
		rootID = run.OriginalRunID
	}
	// One hash over the whole turn (both sides): a replay of the identical
	// turn reproduces both IDs exactly, while a later turn that happens to
	// reuse a call ID but produces a different result gets fresh IDs.
	h := sha256.New()
	fmt.Fprintf(h, "%s|%s", rootID, run.ConversationID)
	for _, b := range activity.AssistantBlocks {
		h.Write(b)
		h.Write([]byte{0})
	}
	h.Write([]byte{1})
	for _, b := range activity.ResultBlocks {
		h.Write(b)
		h.Write([]byte{0})
	}
	turnHash := hex.EncodeToString(h.Sum(nil))[:32]
	var assistant, result *domain.Message
	if parts := rawParts(activity.AssistantBlocks); len(parts) > 0 {
		assistant = &domain.Message{
			ID: "turn-" + turnHash + "-assistant", ConversationID: run.ConversationID,
			Role: domain.RoleAssistant, Content: parts, CreatedAt: now,
		}
	}
	if parts := rawParts(activity.ResultBlocks); len(parts) > 0 {
		result = &domain.Message{
			ID: "turn-" + turnHash + "-result", ConversationID: run.ConversationID,
			Role: domain.RoleUser, Content: parts, CreatedAt: now,
		}
	}
	if err := s.store.CommitTurnTx(ctx, assistant, result, activity.Usage, run.ID); err != nil {
		return fmt.Errorf("commit tool turn: %w", err)
	}
	return nil
}

// emitUIBlock persists the validated spec as a versioned RunEvent so a reload
// can re-render the block from stored spec and artifact references.
func (s *Service) emitUIBlock(ctx context.Context, stream *eventStream, runID string, block *domain.UIBlockSignal) {
	if block == nil {
		return
	}
	payload := genui.BlockEvent{
		SchemaVersion: genui.SchemaVersion, BlockID: block.BlockID,
		Spec: block.Spec, Reason: block.Reason,
	}
	_ = s.emit(ctx, stream, runID, domain.EventUIBlock, payload)
}

func uiBlockContent(block domain.UIBlockSignal) json.RawMessage {
	encoded, _ := model.MarshalDeterministic(struct {
		Type    string          `json:"type"`
		BlockID string          `json:"blockId"`
		Spec    json.RawMessage `json:"spec,omitempty"`
		Reason  string          `json:"reason,omitempty"`
	}{Type: "ui_block", BlockID: block.BlockID, Spec: block.Spec, Reason: block.Reason})
	return encoded
}

// SaveUIState appends a small, user-committed state patch. It validates keys
// against the stored spec when available and never treats a patch as a tool
// call or a model request.
func (s *Service) SaveUIState(ctx context.Context, runID, blockID string, patch json.RawMessage) error {
	if len(patch) == 0 || len(patch) > genui.MaxPatchBytes {
		return domain.ErrInvalidArgument
	}
	if s.genui != nil {
		if stored, ok := s.genui.Get(blockID); ok {
			var spec genui.Spec
			if err := json.Unmarshal(stored, &spec); err != nil {
				return domain.ErrInvalidArgument
			}
			if err := genui.ValidatePatch(patch, spec); err != nil {
				return err
			}
		}
	}
	payload := genui.UIStateEvent{
		SchemaVersion: genui.SchemaVersion, BlockID: blockID, RunID: runID, Patch: patch,
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.store.AppendRunEvent(ctx, runID, domain.EventUIState, raw)
	return err
}

// projectRoot converts a project root_uri to a filesystem path. An empty or
// non-file URI yields no root, which keeps the no-project sentinel isolated.
func projectRoot(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	u, err := url.Parse(trimmed)
	if err == nil && u.Scheme == "file" {
		return u.Path
	}
	if err == nil && u.Scheme != "" {
		return ""
	}
	return trimmed
}

func rawParts(blocks []json.RawMessage) []domain.ContentPart {
	parts := make([]domain.ContentPart, 0, len(blocks))
	for _, raw := range blocks {
		var probe struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(raw, &probe) != nil {
			continue
		}
		parts = append(parts, domain.ContentPart{Type: probe.Type, Raw: append(json.RawMessage(nil), raw...)})
	}
	return parts
}
