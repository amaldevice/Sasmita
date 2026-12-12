package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

// memoryStore is the app-owned CheckpointStore seam: the same map survives a
// simulated process restart between two loop agents.
type memoryStore map[string][]byte

func (s memoryStore) Get(_ context.Context, id string) ([]byte, bool, error) {
	raw, ok := s[id]
	return raw, ok, nil
}

func (s memoryStore) Set(_ context.Context, id string, raw []byte) error {
	s[id] = append([]byte(nil), raw...)
	return nil
}

// The approval pause persists the bounded revision budget, not just working
// history: an artifact rejected twice keeps two attempts and its reason when
// the checkpoint is restored into a fresh loop (#144).
func TestApprovalCheckpointPreservesRevisionBudget(t *testing.T) {
	states := memoryStore{}
	eng := &engine{cfg: Config{States: states}}
	call := model.ToolCall{ID: "c1", Name: "rewrite_artifact", Input: json.RawMessage(`{"id":"art1"}`)}
	other := model.ToolCall{ID: "c2", Name: "edit_artifact", Input: json.RawMessage(`{"id":"art2"}`)}

	paused := &loopAgent{engine: eng, req: Request{RunID: "run-1"}}
	rev := paused.revisionFor(call)
	rev.Attempts, rev.Reason, rev.Ref = 2, "source is empty", "artifact://art1"
	paused.revisionFor(other).Attempts = 1
	paused.saveCheckpoint(context.Background())

	resumed := &loopAgent{engine: eng, req: Request{RunID: "run-1", CheckpointID: "run-1"}}
	resumed.restoreCheckpoint(context.Background())

	rev = resumed.revisionFor(call)
	if rev.Attempts != 2 || rev.Reason != "source is empty" || rev.Ref != "artifact://art1" {
		t.Fatalf("restored revision = %+v, want 2 attempts, reason and ref preserved", rev)
	}
	if got := resumed.revisionFor(other).Attempts; got != 1 {
		t.Fatalf("restored second artifact attempts = %d, want 1", got)
	}
	if !artifacts.CanRevise(rev.Attempts) {
		t.Fatalf("restored budget of %d attempts leaves no room before the cap", rev.Attempts)
	}
	rev.Attempts++
	if artifacts.CanRevise(rev.Attempts) {
		t.Fatalf("a third attempt after restore must hit the cap of %d", artifacts.MaxReviseAttempts)
	}
}

// crashOnThirdGate allows the first two calls and then aborts the run, as a
// process death would after the approval pause checkpoint was written.
type crashOnThirdGate struct{ calls int }

func (g *crashOnThirdGate) Authorize(context.Context, ApprovalRequest) (ApprovalResult, error) {
	g.calls++
	if g.calls >= 3 {
		return ApprovalResult{}, context.Canceled
	}
	return ApprovalResult{Allowed: true}, nil
}

// rejectedRevisionProvider proposes the same invalid rewrite for its first
// `turns` calls, so every executed attempt is a genuine validation rejection.
type rejectedRevisionProvider struct {
	turns int
	calls int
}

func (p *rejectedRevisionProvider) Name() string { return "rejected-revision" }

func (p *rejectedRevisionProvider) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	if p.calls > p.turns {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "giving up"})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
		ID: "c1", Name: "rewrite_artifact", Input: json.RawMessage(`{"id":"art1","source":"  "}`),
	}})
	return nil
}

// Seam 1 restart: two validation rejections happen before the approval pause.
// A new engine instance resumes from the stored checkpoint and may make only
// one more attempt before the bounded revision cap is enforced (#144).
func TestResumeFromApprovalCheckpointKeepsRevisionCap(t *testing.T) {
	ctx := context.Background()
	states := memoryStore{}
	registry := testArtifactRegistry(t)

	first := New(Config{
		Provider: &rejectedRevisionProvider{turns: 3}, Tools: registry, States: states,
		Approvals: &crashOnThirdGate{}, NewID: func() string { return "id" },
	})
	var pausedKinds []domain.AgentSignalKind
	_, err := first.Run(ctx, Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "fake",
	}, func(sig domain.AgentSignal) { pausedKinds = append(pausedKinds, sig.Kind) })
	if err != context.Canceled {
		t.Fatalf("paused run error = %v, want context.Canceled", err)
	}
	if containsKind(pausedKinds, domain.AgentArtifactRejected) {
		t.Fatalf("two attempts must not reach the cap: %v", pausedKinds)
	}

	// New process: a fresh engine and loop share only the stored checkpoint.
	// The in-flight turn replays without re-streaming (#229): its pending
	// call executes once as attempt three, hits the cap, and the model then
	// answers with plain text.
	second := New(Config{
		Provider: &rejectedRevisionProvider{turns: 0}, Tools: registry, States: states,
		NewID: func() string { return "id" },
	})
	var signals []domain.AgentSignal
	if _, err := second.Run(ctx, Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
	}, func(sig domain.AgentSignal) { signals = append(signals, sig) }); err != nil {
		t.Fatalf("resumed run: %v", err)
	}

	var rejections []*domain.ArtifactRejectionSignal
	cappedAttempts := 0
	for _, sig := range signals {
		switch sig.Kind {
		case domain.AgentArtifactRejected:
			rejections = append(rejections, sig.ArtifactRejection)
		case domain.AgentToolFailed:
			if strings.Contains(sig.Tool.Error, "(attempt 3 of 3)") {
				cappedAttempts++
			}
		}
	}
	if len(rejections) != 1 {
		t.Fatalf("artifact rejections after resume = %d, want exactly 1", len(rejections))
	}
	if got := rejections[0]; got.Attempts != artifacts.MaxReviseAttempts ||
		got.Ref != "artifact://art1" || !strings.Contains(got.Reason, artifacts.ErrEmptySource.Error()) {
		t.Fatalf("rejection after resume = %+v, want attempt %d with the preserved reason", got, artifacts.MaxReviseAttempts)
	}
	if cappedAttempts != 1 {
		t.Fatalf("executions reaching the cap after resume = %d, want exactly 1 (the replayed pending call)", cappedAttempts)
	}
}

func testArtifactRegistry(t *testing.T) *tools.Registry {
	t.Helper()
	store := artifacts.NewStore(t.TempDir())
	store.NewID = func() string { return "art1" }
	svc := &artifacts.Service{Store: store}
	if _, err := svc.Create(context.Background(), artifacts.CreateInput{
		Source: "<p>valid</p>", SourceKind: artifacts.SourceHTML,
	}); err != nil {
		t.Fatalf("seed artifact: %v", err)
	}
	return tools.New(tools.Config{ArtifactsDir: t.TempDir(), Artifacts: svc})
}

func containsKind(kinds []domain.AgentSignalKind, want domain.AgentSignalKind) bool {
	for _, kind := range kinds {
		if kind == want {
			return true
		}
	}
	return false
}
