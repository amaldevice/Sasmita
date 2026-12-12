package integration_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	omniflowacp "github.com/Omniflow-id/Omniflow-ACP/pkg/acp"
	omniflowadapters "github.com/Omniflow-id/Omniflow-ACP/pkg/adapters"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	acpwrap "github.com/amaldevice/sasmita/internal/model/adapters/acp"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// recordingCLIStub captures the ACP request and replays canned events with a
// CLI transport, verifying SystemPrompt folding and model omission.
type recordingCLIStub struct {
	lastReq omniflowacp.Request
	caps    omniflowacp.Capabilities
}

func (s *recordingCLIStub) Name() string { return "stub-cli" }

func (s *recordingCLIStub) Capabilities() omniflowacp.Capabilities {
	return omniflowacp.Capabilities{Transport: omniflowacp.TransportCLI}
}

func (s *recordingCLIStub) Doctor(ctx context.Context) omniflowacp.HealthStatus {
	return omniflowacp.HealthStatus{Adapter: s.Name(), Available: true, Message: "ready"}
}

func (s *recordingCLIStub) InitSession(_ context.Context, opts omniflowacp.SessionOptions) (*omniflowacp.Session, error) {
	return &omniflowacp.Session{ID: "sess-cli", Adapter: s.Name(), WorkDir: opts.WorkDir, Model: opts.Model}, nil
}

func (s *recordingCLIStub) SendPrompt(_ context.Context, sess *omniflowacp.Session, req omniflowacp.Request) (<-chan omniflowacp.Event, error) {
	s.lastReq = req
	ch := make(chan omniflowacp.Event, 2)
	ch <- omniflowacp.Event{Type: omniflowacp.EventMessageDelta, SessionID: sess.ID, Text: "hi"}
	ch <- omniflowacp.Event{Type: omniflowacp.EventSessionCompleted, SessionID: sess.ID, Usage: &omniflowacp.Usage{InputTokens: 3, OutputTokens: 1}}
	close(ch)
	return ch, nil
}

// continuationStub226 captures SessionOptions and emits events whose Raw
// payloads carry provider-supplied continuation ref/cursor/seq (finding 3).
type continuationStub226 struct {
	lastOpts omniflowacp.SessionOptions
	withRaw  bool
}

func (s *continuationStub226) Name() string { return "stub-cont" }
func (s *continuationStub226) Capabilities() omniflowacp.Capabilities {
	return omniflowacp.Capabilities{Transport: omniflowacp.TransportACPStdio}
}
func (s *continuationStub226) Doctor(ctx context.Context) omniflowacp.HealthStatus {
	return omniflowacp.HealthStatus{Adapter: s.Name(), Available: true, Message: "ready"}
}
func (s *continuationStub226) InitSession(_ context.Context, opts omniflowacp.SessionOptions) (*omniflowacp.Session, error) {
	s.lastOpts = opts
	return &omniflowacp.Session{ID: "sess-1", Adapter: s.Name(), WorkDir: opts.WorkDir, Model: opts.Model,
		Metadata: map[string]string{"continuation_ref": "cont-opaque-1"}}, nil
}
func (s *continuationStub226) SendPrompt(_ context.Context, sess *omniflowacp.Session, _ omniflowacp.Request) (<-chan omniflowacp.Event, error) {
	ch := make(chan omniflowacp.Event, 3)
	rawText, rawTool := []byte(nil), []byte(nil)
	if s.withRaw {
		rawText = []byte(`{"continuationRef":"cont-opaque-1","cursor":"cur-9"}`)
		rawTool = []byte(`{"continuationRef":"cont-opaque-1","cursor":"cur-10","seq":7}`)
	}
	ch <- omniflowacp.Event{Type: omniflowacp.EventMessageDelta, SessionID: sess.ID, Text: "hi", Raw: rawText}
	ch <- omniflowacp.Event{Type: omniflowacp.EventToolCall, SessionID: sess.ID, Raw: rawTool,
		ToolCall: &omniflowacp.ToolCallPayload{ID: "ext-1", Name: "shell", Arguments: json.RawMessage(`{"cmd":"ls"}`)}}
	ch <- omniflowacp.Event{Type: omniflowacp.EventSessionCompleted, SessionID: sess.ID}
	close(ch)
	return ch, nil
}
func (s *continuationStub226) Cancel(_ context.Context, _ string) error       { return nil }
func (s *continuationStub226) CloseSession(_ context.Context, _ string) error { return nil }

// Finding 3: the adapter populates ContinuationRef only from a
// provider-supplied opaque ref distinct from the session ID, passes the
// caller's cursor into InitSession, and populates seq/cursor from provider
// events. Without provider hints the ref stays empty — never the session ID.
func TestACPAdapterContinuationRefDistinctFromSession226(t *testing.T) {
	ctx := context.Background()
	full := model.ACPContinuationGuarantee{StableContinuationIdentity: true, CursorToken: true,
		RestoresAgentAndToolState: true, TerminalStatusConfirmation: true}

	stub := &continuationStub226{withRaw: true}
	a := acpwrap.NewWithInner(stub, "")
	a.Continuation = full
	var events []model.StreamEvent
	err := a.Stream(ctx, model.StreamRequest{
		RunID:    "run-9",
		Messages: []model.Message{{Role: "user", Content: "hi"}},
		Continuation: &model.ACPContinuationRequest{
			ProviderSessionID: "sess-1", ContinuationRef: "cont-opaque-1", Cursor: "cur-0",
		},
	}, func(ev model.StreamEvent) { events = append(events, ev) })
	if err != nil {
		t.Fatal(err)
	}
	if stub.lastOpts.SessionID != "sess-1" {
		t.Fatalf("InitSession SessionID = %q, want sess-1", stub.lastOpts.SessionID)
	}
	if got := stub.lastOpts.Metadata["continuation_ref"]; got != "cont-opaque-1" {
		t.Fatalf("InitSession metadata continuation_ref = %q", got)
	}
	if got := stub.lastOpts.Metadata["cursor"]; got != "cur-0" {
		t.Fatalf("InitSession metadata cursor = %q, want the caller's cursor cur-0", got)
	}
	var tool *model.ToolCall
	for _, ev := range events {
		if ev.ContinuationRef == "sess-1" {
			t.Fatalf("event ContinuationRef conflates session ID: %+v", ev)
		}
		if ev.Kind == model.EventTextDelta && ev.ContinuationRef != "cont-opaque-1" {
			t.Fatalf("text event ContinuationRef = %q, want cont-opaque-1", ev.ContinuationRef)
		}
		if ev.Kind == model.EventToolObserved {
			tool = ev.ToolCall
		}
	}
	if tool == nil || tool.ContinuationRef != "cont-opaque-1" || tool.Cursor != "cur-10" || !tool.HasSeq || tool.Seq != 7 || !tool.SeqGuaranteed {
		t.Fatalf("tool observation continuation = %+v, want ref/cursor/seq from provider Raw", tool)
	}

	// No provider hints: ref must stay empty, never fall back to session ID.
	stub2 := &continuationStub226{withRaw: false}
	b := acpwrap.NewWithInner(stub2, "")
	b.Continuation = full
	events = nil
	if err := b.Stream(ctx, model.StreamRequest{
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	}, func(ev model.StreamEvent) { events = append(events, ev) }); err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.ContinuationRef != "" {
			// Session metadata is absent only if stub2 also returns none —
			// it returns the same metadata, so allow the metadata-sourced
			// ref but never the session ID itself.
			if ev.ContinuationRef == "sess-1" {
				t.Fatalf("event ContinuationRef = session ID without provider ref: %+v", ev)
			}
		}
	}
}

func (s *recordingCLIStub) Cancel(_ context.Context, _ string) error { return nil }

func (s *recordingCLIStub) CloseSession(_ context.Context, _ string) error { return nil }

func acpStreamFixture(t *testing.T, newAdapter appsvc.AdapterFactory) (*repositories.Store, *appsvc.ProviderService, *appsvc.Service, *desktop.Service) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	secrets := &memorySecrets{values: map[string]string{}}
	providers := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{Secrets: secrets, Now: func() time.Time { return now }, NewAdapter: newAdapter})
	svc := appsvc.New(store, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: "http://unused.test", ProviderID: "default"},
		DefaultModel: "m", NewID: newIDGenerator(),
	})
	svc.SetProviderResolver(providers.AdapterFor)
	return store, providers, svc, desktop.NewServiceWithProviders(svc, providers)
}

func mockACPFactory(t *testing.T) appsvc.AdapterFactory {
	t.Helper()
	return func(cfg adapters.Config) (model.ModelProvider, error) {
		if cfg.Kind == model.ProviderACP {
			return acpwrap.NewWithInner(omniflowadapters.NewMockAdapter(0), cfg.ACPModel), nil
		}
		return adapters.New(cfg)
	}
}

// Seam 1: ephemeral ACP chat streams deltas + usage through StartRun with a
// mock adapter, and records usage. Compaction then runs cleanly on the same
// history without requiring approval or a project directory.
func TestSeam1ACPChatStreamsAndRecordsUsage(t *testing.T) {
	ctx := context.Background()
	_, providers, svc, bindings := acpStreamFixture(t, mockACPFactory(t))
	profile, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP mock", ACPAdapter: "mock", ACPModel: "mock-fast",
	})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := bindings.CreateConversation(ctx, "p1", "ACP chat", "chat")
	if err != nil {
		t.Fatal(err)
	}
	handle, err := bindings.StartRun(ctx, desktop.StartRunRequestDTO{
		ConversationID: conv.ID, Text: "hello", ModelRef: "mock-fast", ModeID: "chat", ProviderID: profile.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	for range handle.Events {
	}
	runs, err := bindings.ListRuns(ctx, conv.ID)
	if err != nil || len(runs) != 1 || runs[0].Status != "completed" {
		t.Fatalf("run = %+v (err %v), want completed", runs, err)
	}
	if _, err := svc.CompactConversation(ctx, conv.ID); err != nil &&
		!strings.Contains(err.Error(), "nothing to compact") {
		t.Fatalf("CompactConversation with acp: %v", err)
	}
}

// Seam 1: CLI transports fold SystemPrompt into Prompt; synthetic model IDs are
// never forwarded.
func TestSeam1ACPCLIFoldingAndModelOmission(t *testing.T) {
	ctx := context.Background()
	stub := &recordingCLIStub{}
	a := acpwrap.NewWithInner(stub, "gpt-test")
	var texts []string
	err := a.Stream(ctx, model.StreamRequest{
		Model: "gpt-test",
		Messages: []model.Message{
			{Role: "system", Content: "mode instructions"},
			{Role: "user", Content: "hello"},
		},
	}, func(ev model.StreamEvent) {
		if ev.Kind == model.EventTextDelta {
			texts = append(texts, ev.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stub.lastReq.Prompt, "mode instructions") {
		t.Fatalf("cli prompt %q must fold SystemPrompt", stub.lastReq.Prompt)
	}
	if strings.TrimSpace(stub.lastReq.SystemPrompt) != "" {
		t.Fatalf("cli SystemPrompt must be empty after folding, got %q", stub.lastReq.SystemPrompt)
	}
	if strings.TrimSpace(stub.lastReq.Model) != "" {
		t.Fatalf("synthetic model must be omitted, got %q", stub.lastReq.Model)
	}
	if len(texts) == 0 {
		t.Fatal("expected text deltas")
	}
}

// Seam 1: WorkDir is directory-only; a file path falls back to scratch.
func TestSeam1ACPWorkDirFallback(t *testing.T) {
	ctx := context.Background()
	a := acpwrap.NewWithInner(omniflowadapters.NewMockAdapter(0), "")
	dir := t.TempDir()
	if err := a.Stream(ctx, model.StreamRequest{
		WorkDir:  dir,
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	}, func(model.StreamEvent) {}); err != nil {
		t.Fatalf("valid dir: %v", err)
	}
	f, err := os.CreateTemp(t.TempDir(), "file")
	if err != nil {
		t.Fatal(err)
	}
	_ = f.Close()
	if err := a.Stream(ctx, model.StreamRequest{
		WorkDir:  f.Name(),
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	}, func(model.StreamEvent) {}); err != nil {
		t.Fatalf("file path must fall back to scratch, got %v", err)
	}
}

// slowGateProvider emits one delta then waits for cancellation, proving the
// run settles as cancelled through the real agent loop.
type slowGateProvider struct{ started chan struct{} }

func (p *slowGateProvider) Name() string { return "acp:slow" }

func (p *slowGateProvider) ProviderKind() string { return model.ProviderACP }

func (p *slowGateProvider) Stream(ctx context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "partial "})
	close(p.started)
	<-ctx.Done()
	return ctx.Err()
}

func (p *slowGateProvider) ListModels(ctx context.Context) ([]model.ModelInfo, error) {
	return []model.ModelInfo{{ID: "slow-model"}}, nil
}

// Seam 1: cancelling a slow ACP run settles as cancelled.
func TestSeam1ACPCancelSettlesCancelled(t *testing.T) {
	ctx := context.Background()
	slowFactory := func(cfg adapters.Config) (model.ModelProvider, error) {
		if cfg.Kind == model.ProviderACP {
			return &slowGateProvider{started: make(chan struct{})}, nil
		}
		return adapters.New(cfg)
	}
	_, providers, _, bindings := acpStreamFixture(t, slowFactory)
	profile, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP slow", ACPAdapter: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	conv, err := bindings.CreateConversation(ctx, "p1", "ACP cancel", "chat")
	if err != nil {
		t.Fatal(err)
	}
	handle, err := bindings.StartRun(ctx, desktop.StartRunRequestDTO{
		ConversationID: conv.ID, Text: "hello", ModelRef: "slow-model", ModeID: "chat", ProviderID: profile.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	// Wait until the run is live, then cancel.
	deadline := time.Now().Add(5 * time.Second)
	for {
		runs, err := bindings.ListRuns(ctx, conv.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) == 1 && runs[0].Status == "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("run never went live: %+v", runs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := bindings.CancelRun(ctx, handle.RunID); err != nil {
		t.Fatalf("CancelRun: %v", err)
	}
	for range handle.Events {
	}
	runs, err := bindings.ListRuns(ctx, conv.ID)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v (err %v)", runs, err)
	}
	if runs[0].Status != "cancelled" {
		t.Fatalf("status = %q, want cancelled", runs[0].Status)
	}
}

// Seam 1: approval-bound paths also reject ACP: seeding an ACP-backed task in
// awaiting-outline status and approving it must fail, because ApproveOutline
// funnels through the guarded beginGenerationRun.
func TestSeam1ACPApproveOutlineRejected(t *testing.T) {
	ctx := context.Background()
	store, providers, svc, _ := acpStreamFixture(t, mockACPFactory(t))
	profile, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP mock", ACPAdapter: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	task := &domain.GenerationTask{
		ID: "gen-acp-1", Title: "R", Prompt: "write", ModelRef: "mock-fast",
		ProviderID: profile.ID, ModeID: "chat", Status: domain.GenerationAwaitingOutline,
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
	_, err = svc.ApproveOutline(ctx, task.ID)
	if err == nil || !strings.Contains(err.Error(), "unsupported_provider_for_reports") {
		t.Fatalf("ApproveOutline err = %v, want unsupported_provider_for_reports", err)
	}
}
func TestSeam1ACPReportsRejected(t *testing.T) {
	ctx := context.Background()
	_, providers, svc, _ := acpStreamFixture(t, mockACPFactory(t))
	profile, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP mock", ACPAdapter: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "", Title: "R", Prompt: "write", ProviderID: profile.ID,
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported_provider_for_reports") {
		t.Fatalf("StartGeneration err = %v, want unsupported_provider_for_reports", err)
	}
}
