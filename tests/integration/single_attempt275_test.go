package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/policy"
)

// gatedTextProvider275 blocks every Stream call on release (a gate, never a
// sleep) and then answers with plain text, so an attempt stays active until
// the test lets it finish.
type gatedTextProvider275 struct {
	started chan struct{}
	release chan struct{}
}

func newGatedTextProvider275() *gatedTextProvider275 {
	return &gatedTextProvider275{started: make(chan struct{}, 16), release: make(chan struct{})}
}

func (*gatedTextProvider275) Name() string { return "gated-text-275" }

func (p *gatedTextProvider275) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	select {
	case p.started <- struct{}{}:
	default:
	}
	<-p.release
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "jawaban 275"})
	return nil
}

func (p *gatedTextProvider275) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-p.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider never started")
	}
}

// gatedToolProvider275 blocks the first Stream call on release, then proposes
// the approval-gated write_artifact call; later turns answer with text.
type gatedToolProvider275 struct {
	started chan struct{}
	release chan struct{}
	mu      sync.Mutex
	calls   int
}

func newGatedToolProvider275() *gatedToolProvider275 {
	return &gatedToolProvider275{started: make(chan struct{}, 16), release: make(chan struct{})}
}

func (*gatedToolProvider275) Name() string { return "gated-tool-275" }

func (p *gatedToolProvider275) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	select {
	case p.started <- struct{}{}:
	default:
	}
	<-p.release
	if n == 1 {
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "write-1", Name: "write_artifact", Input: append(json.RawMessage(nil), approvalTool...),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "Lanjut setelah keputusan."})
	return nil
}

func (p *gatedToolProvider275) waitStarted(t *testing.T) {
	t.Helper()
	select {
	case <-p.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider never started")
	}
}

// seedInterrupted275 plants one interrupted run with its canonical user turn.
func seedInterrupted275(t *testing.T, svcConvID, runID, text string, store interface {
	CreateRun(context.Context, *domain.Run) error
	AddMessage(context.Context, *domain.Message) error
}) {
	t.Helper()
	ctx := context.Background()
	if err := store.CreateRun(ctx, &domain.Run{ID: runID, ConversationID: svcConvID, Status: domain.RunInterrupted,
		ModelRef: "gated", ModeID: "chat", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(ctx, &domain.Message{ID: "u-" + runID, ConversationID: svcConvID, Role: domain.RoleUser,
		Content: domain.TextContent(text), CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
}

func attemptsOf275(t *testing.T, store interface {
	ListRuns(context.Context, string) ([]domain.Run, error)
}, convID, originalID string) []domain.Run {
	t.Helper()
	runs, err := store.ListRuns(context.Background(), convID)
	if err != nil {
		t.Fatal(err)
	}
	var out []domain.Run
	for _, r := range runs {
		if r.OriginalRunID == originalID {
			out = append(out, r)
		}
	}
	return out
}

// Bug 7 (#275): two concurrent resumes of the same interrupted run produce
// exactly one active attempt; the loser gets a clear transition error and
// leaves no run row behind.
func TestSeam1ConcurrentResumesSingleActiveAttempt275(t *testing.T) {
	ctx := context.Background()
	provider := newGatedTextProvider275()
	svc, store := stateTestService(t, filepath.Join(t.TempDir(), "sasmita.db"), provider)
	seedInterrupted275(t, "c1", "stale", "pertanyaan asal", store)

	goSignal := make(chan struct{})
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-goSignal
			h, err := svc.ResumeRun(ctx, "stale")
			if err == nil {
				// Keep the winning handle reachable for draining below via
				// the store; the goroutine only reports the outcome.
				_ = h
			}
			results <- err
		}()
	}
	close(goSignal)
	wg.Wait()
	close(results)

	var successes int
	for err := range results {
		if err == nil {
			successes++
		} else if !errors.Is(err, domain.ErrIllegalTransition) {
			t.Fatalf("losing resume error = %v, want ErrIllegalTransition", err)
		}
	}
	if successes != 1 {
		t.Fatalf("concurrent resumes succeeded %d times, want exactly 1", successes)
	}
	attempts := attemptsOf275(t, store, "c1", "stale")
	if len(attempts) != 1 {
		t.Fatalf("attempt rows for stale = %d (%+v), want exactly 1 (rejected resume stores nothing)", len(attempts), attempts)
	}
	provider.waitStarted(t)
	close(provider.release)
	// The single attempt must still be able to finish cleanly.
	deadline := time.After(5 * time.Second)
	for {
		got, err := store.GetRun(ctx, attempts[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status == domain.RunCompleted {
			break
		}
		select {
		case <-deadline:
			t.Fatalf("attempt status = %s, want completed", got.Status)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// Bug 7 (#275): a manual Continue while another attempt is already active is
// rejected and stores no run row.
func TestSeam1SecondResumeWhileActiveRejected275(t *testing.T) {
	ctx := context.Background()
	provider := newGatedTextProvider275()
	svc, store := stateTestService(t, filepath.Join(t.TempDir(), "sasmita.db"), provider)
	seedInterrupted275(t, "c1", "stale", "pertanyaan asal", store)

	first, err := svc.ResumeRun(ctx, "stale")
	if err != nil {
		t.Fatalf("first ResumeRun: %v", err)
	}
	provider.waitStarted(t)
	before := attemptsOf275(t, store, "c1", "stale")
	if len(before) != 1 {
		t.Fatalf("attempts after first resume = %d, want 1", len(before))
	}
	if _, err := svc.ResumeRun(ctx, "stale"); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second ResumeRun while active = %v, want ErrIllegalTransition", err)
	}
	if got := attemptsOf275(t, store, "c1", "stale"); len(got) != 1 {
		t.Fatalf("attempts after rejected resume = %d (%+v), want 1 (no leftover row)", len(got), got)
	}
	close(provider.release)
	events := drain(t, first)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("first attempt terminal = %q, want completed", events[len(events)-1].Type)
	}
}

// Bug 7 (#275): once the previous attempt has stopped, resuming again behaves
// as before (a new attempt tied to the same origin).
func TestSeam1ResumeAfterAttemptStopped275(t *testing.T) {
	ctx := context.Background()
	svc, store := stateTestService(t, filepath.Join(t.TempDir(), "sasmita.db"), answerProvider{answer: "selesai"})
	seedInterrupted275(t, "c1", "stale", "pertanyaan asal", store)

	first, err := svc.ResumeRun(ctx, "stale")
	if err != nil {
		t.Fatalf("first ResumeRun: %v", err)
	}
	events := drain(t, first)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("first attempt terminal = %q, want completed", events[len(events)-1].Type)
	}
	second, err := svc.ResumeRun(ctx, "stale")
	if err != nil {
		t.Fatalf("ResumeRun after previous attempt stopped: %v", err)
	}
	events = drain(t, second)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("second attempt terminal = %q, want completed", events[len(events)-1].Type)
	}
	if got := attemptsOf275(t, store, "c1", "stale"); len(got) != 2 {
		t.Fatalf("attempts = %d (%+v), want 2 sequential attempts", len(got), got)
	}
}

// Bug 7 (#275): two different origin runs do not block each other.
func TestSeam1DifferentOriginsDoNotBlock275(t *testing.T) {
	ctx := context.Background()
	provider := newGatedTextProvider275()
	svc, store := stateTestService(t, filepath.Join(t.TempDir(), "sasmita.db"), provider)
	seedInterrupted275(t, "c1", "stale-a", "pertanyaan a", store)
	now := time.Now()
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c2", ProjectID: "p1", Title: "Kedua", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	seedInterrupted275(t, "c2", "stale-b", "pertanyaan b", store)

	first, err := svc.ResumeRun(ctx, "stale-a")
	if err != nil {
		t.Fatalf("ResumeRun(a): %v", err)
	}
	provider.waitStarted(t)
	second, err := svc.ResumeRun(ctx, "stale-b")
	if err != nil {
		t.Fatalf("ResumeRun(b) while a is active: %v", err)
	}
	if got := attemptsOf275(t, store, "c1", "stale-a"); len(got) != 1 {
		t.Fatalf("attempts of a = %d, want 1", len(got))
	}
	if got := attemptsOf275(t, store, "c2", "stale-b"); len(got) != 1 {
		t.Fatalf("attempts of b = %d, want 1", len(got))
	}
	close(provider.release)
	events := drain(t, first)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("attempt a terminal = %q, want completed", events[len(events)-1].Type)
	}
	events = drain(t, second)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("attempt b terminal = %q, want completed", events[len(events)-1].Type)
	}
}

// seedPendingApproval275 seeds an interrupted origin run plus its pending
// approval card (exact args/policy binding) on one service, mirroring the
// state the #230 restart tests reach after RecoverStaleRuns. No checkpoint
// is seeded, so a resumed attempt streams the provider first and only then
// re-Authorizes — the gate that makes the Continue-first ordering below
// deterministic on a single SQLite handle.
func seedPendingApproval275(t *testing.T, provider model.ModelProvider) (*appsvc.Service, *repositories.Store, domain.Approval, string) {
	t.Helper()
	ctx := context.Background()
	svc, store := newApprovalService(t, filepath.Join(t.TempDir(), "sasmita.db"), provider)
	seedInterrupted275(t, "c1", "stale", "tulis chart", store)
	approval := domain.Approval{
		ID: "appr-275", RunID: "stale", ConversationID: "c1", CallID: "write-1",
		ToolID: "write_artifact", Mode: "chat", ProjectID: "p1",
		Status:     domain.ApprovalPending,
		Arguments:  append(json.RawMessage(nil), approvalTool...),
		ArgsHash:   policy.HashArguments(approvalTool),
		PolicyHash: policy.New().Snapshot().Hash,
		Action:     "Tulis artifact", Resource: "chart", Impact: "menimpa artifact",
		Message: "setujui?", CreatedAt: time.Now(),
	}
	if err := store.CreateApproval(ctx, &approval); err != nil {
		t.Fatal(err)
	}
	return svc, store, approval, "stale"
}

// Bug 7 (#275): a Continue attempt is already active — gated inside the
// provider, before it re-proposes the tool call, so no approval waiter
// exists yet — when the approval card is answered. The decision must be
// stored without error seen by the caller, exactly one attempt stays
// active, and that attempt then executes the approved call exactly once.
func TestSeam1ApprovalAnsweredWhileContinueActive275(t *testing.T) {
	ctx := context.Background()
	provider := newGatedToolProvider275()
	svc, store, approval, originalID := seedPendingApproval275(t, provider)

	continued, err := svc.ResumeRun(ctx, originalID)
	if err != nil {
		t.Fatalf("Continue (ResumeRun): %v", err)
	}
	provider.waitStarted(t)

	handle, err := svc.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval while Continue active = %v, want nil (decision recorded, no error)", err)
	}
	if handle != nil {
		t.Fatalf("ResolveApproval started a second attempt %q, want nil", handle.RunID)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil || stored.Status != domain.ApprovalResolved || stored.Decision != domain.ApprovalAllowOnce {
		t.Fatalf("stored approval = %+v (err %v), want resolved allow_once", stored, err)
	}
	if got := attemptsOf275(t, store, "c1", originalID); len(got) != 1 {
		t.Fatalf("attempts of origin = %d (%+v), want exactly 1", len(got), got)
	}

	close(provider.release)
	events := drain(t, continued)
	if countEvents230(events, domain.EventToolExecuted) != 1 {
		t.Fatalf("tool.executed count in %+v, want exactly 1", events)
	}
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("continued attempt terminal = %q, want completed (%+v)", events[len(events)-1].Type, events)
	}
	if got := attemptsOf275(t, store, "c1", originalID); len(got) != 1 {
		t.Fatalf("attempts of origin after drain = %d, want exactly 1", len(got))
	}
}

// Bug 7 (#275), reverse order: the approval auto-resume starts the attempt
// first; a manual Continue afterwards is rejected with a clear transition
// error and stores no run row. The decision stays recorded.
func TestSeam1ContinueAfterApprovalAutoResume275(t *testing.T) {
	ctx := context.Background()
	provider := newGatedToolProvider275()
	svc2, store, approval, originalID := seedPendingApproval275(t, provider)

	handle, err := svc2.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval (auto-resume): %v", err)
	}
	if handle == nil {
		t.Fatal("ResolveApproval on interrupted run returned no handle, want auto-resume attempt")
	}
	provider.waitStarted(t)

	if _, err := svc2.ResumeRun(ctx, originalID); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("Continue after auto-resume = %v, want ErrIllegalTransition", err)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil || stored.Status != domain.ApprovalResolved || stored.Decision != domain.ApprovalAllowOnce {
		t.Fatalf("stored approval = %+v (err %v), want resolved allow_once", stored, err)
	}
	if got := attemptsOf275(t, store, "c1", originalID); len(got) != 1 {
		t.Fatalf("attempts of origin = %d (%+v), want exactly 1 (rejected Continue stores nothing)", len(got), got)
	}

	close(provider.release)
	events := drain(t, handle)
	if countEvents230(events, domain.EventToolExecuted) != 1 {
		t.Fatalf("tool.executed count in %+v, want exactly 1", events)
	}
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("auto-resumed attempt terminal = %q, want completed (%+v)", events[len(events)-1].Type, events)
	}
}

// Bug 7 (#275): retrying a tool call that is waiting on an approval with a
// checkpoint keeps the same origin run. The interrupted run's checkpoint is
// consumed by the resumed attempt, the approval is not asked again, and the
// attempt is tied to the original run (OriginalRunID) — one active attempt.
func TestSeam1RetryToolWithApprovalAndCheckpointKeepsOriginRun275(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc1, store := newApprovalService(t, path, &twoTurnApprovalProvider{})
	h1, _, approval := startUntilApproval(t, svc1)
	originalID := h1.RunID

	// The approval wait wrote a checkpoint for the in-flight tool turn.
	if _, ok, err := store.LoadCheckpoint(ctx, "approval."+originalID); err != nil || !ok {
		t.Fatalf("checkpoint after approval wait: found=%v err=%v", ok, err)
	}

	// New process: the interrupted run and its checkpoint/approval survive.
	svc2, _ := newApprovalServiceOnDB(t, path, &textOnlyProvider230{}, false)
	if recovered, err := svc2.RecoverStaleRuns(ctx); err != nil || len(recovered) != 1 || recovered[0].ID != originalID {
		t.Fatalf("RecoverStaleRuns = %+v (err %v)", recovered, err)
	}

	// Resolving the approval auto-resumes the tool call as a new attempt.
	h2, err := svc2.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if h2 == nil {
		t.Fatal("ResolveApproval returned no resumed attempt handle")
	}
	events := drain(t, h2)
	if countEvents230(events, domain.EventToolExecuted) != 1 {
		t.Fatalf("tool.executed count in %+v, want exactly 1", events)
	}
	if countEvents230(events, domain.EventApprovalRequired) != 0 {
		t.Fatalf("resumed attempt asked for the same approval again: %+v", events)
	}
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("resumed attempt terminal = %q, want completed (%+v)", events[len(events)-1].Type, events)
	}

	// The retried attempt still belongs to the same origin run, exactly one
	// attempt is active, and the checkpoint is consumed (not retained).
	resumed, err := store.GetRun(ctx, h2.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if resumed.OriginalRunID != originalID {
		t.Fatalf("retried attempt OriginalRunID = %q, want the origin run %q", resumed.OriginalRunID, originalID)
	}
	if got := attemptsOf275(t, store, "c1", originalID); len(got) != 1 {
		t.Fatalf("attempts of origin = %d (%+v), want exactly 1", len(got), got)
	}
	if _, ok, err := store.LoadCheckpoint(ctx, "approval."+originalID); err != nil || ok {
		t.Fatalf("checkpoint after completed retry: found=%v err=%v, want consumed", ok, err)
	}
}
