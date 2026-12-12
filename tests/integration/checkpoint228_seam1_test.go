package integration_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// toolTurnProvider228: calculator tool turn (usage 10 out), then final text
// turn (usage 5 out). Usage must be recorded once per turn, not as one
// aggregate row, and the checkpoint must not survive completion.
type toolTurnProvider228 struct{ calls int }

func (*toolTurnProvider228) Name() string { return "turn-fake" }
func (p *toolTurnProvider228) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	if p.calls == 1 {
		emit(model.StreamEvent{Kind: model.EventUsage, Usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 7, OutputTokens: 10}})
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "calculator", Input: json.RawMessage(`{"expression":"1+1"}`),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventUsage, Usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 4, OutputTokens: 5}})
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "answer 2"})
	return nil
}

func TestSeam1AtomicTurnUsagePerTurnAndCheckpointDeleted228(t *testing.T) {
	ctx := context.Background()
	svc, store := newApprovalService(t, filepath.Join(t.TempDir(), "sasmita.db"), &toolTurnProvider228{})
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: "c1", Text: "compute", ModelRef: "fake", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("terminal event = %q, want completed (%v)", events[len(events)-1].Type, events)
	}
	msgs, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 4 {
		t.Fatalf("messages = %d, want user+assistant(tool_use)+user(tool_result)+final", len(msgs))
	}
	if msgs[1].Content[0].Type != "tool_use" || msgs[2].Content[0].Type != "tool_result" {
		t.Fatalf("tool pair = %+v / %+v", msgs[1].Content, msgs[2].Content)
	}
	rows, err := store.ListUsage(ctx, h.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var total int64
	for _, r := range rows {
		total += r.OutputTokens
	}
	if len(rows) != 2 || total != 15 {
		t.Fatalf("usage rows = %+v (total %d), want exactly one row per turn (10+5)", rows, total)
	}
	if _, ok, _ := store.LoadCheckpoint(ctx, "approval."+h.RunID); ok {
		t.Fatal("checkpoint retained after completed (terminal) run")
	}
}

// Restart over the same store: a run paused at Approval keeps its checkpoint
// through RecoverStaleRuns (interrupted), on a fresh service instance.
func TestSeam1CheckpointRetainedForInterruptedAfterRestart228(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc, _ := newApprovalServiceOnDB(t, path, &approvalProvider{}, true)
	h, _, _ := startUntilApproval(t, svc)

	svc2, store2 := newApprovalServiceOnDB(t, path, &approvalProvider{}, false)
	recovered, err := svc2.RecoverStaleRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range recovered {
		if r.ID == h.RunID && r.Status == domain.RunInterrupted {
			found = true
		}
	}
	if !found {
		t.Fatalf("recovered = %+v, want %s interrupted", recovered, h.RunID)
	}
	raw, ok, err := store2.LoadCheckpoint(ctx, "approval."+h.RunID)
	if err != nil || !ok {
		t.Fatalf("checkpoint after restart = ok=%v err=%v, want retained", ok, err)
	}
	var ckpt struct {
		Version int `json:"version"`
		Turn    *struct {
			Calls []struct {
				CallID string `json:"callId"`
				Status string `json:"status"`
			} `json:"calls"`
		} `json:"turn"`
	}
	if err := json.Unmarshal(raw, &ckpt); err != nil {
		t.Fatalf("checkpoint blob: %v", err)
	}
	if ckpt.Version != 2 || ckpt.Turn == nil || len(ckpt.Turn.Calls) != 1 || ckpt.Turn.Calls[0].Status != "pending" {
		t.Fatalf("retained checkpoint = %+v, want v2 with one pending call", ckpt)
	}
	// Cleanup: cancel the abandoned first process's run so its goroutine exits.
	_ = svc.CancelRun(ctx, h.RunID)
	drain(t, h)
}
