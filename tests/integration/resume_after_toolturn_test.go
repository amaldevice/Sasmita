package integration_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// crashAfterToolTurnProvider226: call 1 proposes a calculator tool, call 2
// blocks until released (the "crash during next stream"), later calls answer.
type crashAfterToolTurnProvider226 struct {
	mu      sync.Mutex
	calls   int
	release chan struct{}
	relOnce sync.Once
}

func newCrashAfterToolTurn226() *crashAfterToolTurnProvider226 {
	return &crashAfterToolTurnProvider226{release: make(chan struct{})}
}
func (*crashAfterToolTurnProvider226) Name() string { return "crash-after-tool" }
func (p *crashAfterToolTurnProvider226) releaseAll() {
	p.relOnce.Do(func() { close(p.release) })
}
func (p *crashAfterToolTurnProvider226) callsCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.calls
}
func (p *crashAfterToolTurnProvider226) Stream(ctx context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	p.calls++
	call := p.calls
	p.mu.Unlock()
	switch call {
	case 1:
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "calculator", Input: json.RawMessage(`{"expression":"1+1"}`),
		}})
		return nil
	case 2:
		select {
		case <-p.release:
		case <-ctx.Done():
		}
		return ctx.Err()
	default:
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "answer after resume"})
		return nil
	}
}

// Finding 4: ResumeRun after a committed tool turn. The latest user message
// is the tool_result turn (Text()==""), so the original prompt must be
// reconstructed by skipping tool_result user turns — not by taking the last
// user message literally.
func TestResumeRunAfterCommittedToolTurn226(t *testing.T) {
	ctx := context.Background()
	fake := newCrashAfterToolTurn226()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc1, store := newApprovalService(t, path, fake)
	h, err := svc1.StartRun(ctx, domain.StartRunRequest{
		ConversationID: "c1", Text: "compute for me", ModelRef: "fake", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	rootID := h.RunID
	// Wait until the tool pair is committed (user tool_result turn exists).
	deadline := time.Now().Add(10 * time.Second)
	for {
		msgs, _ := store.ListMessages(ctx, "c1", 0)
		if len(msgs) >= 3 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("tool pair never committed: %+v", msgs)
		}
		time.Sleep(10 * time.Millisecond)
	}
	// "Restart": a fresh service over the same DB recovers the run to
	// interrupted while the first process's stream is still blocked.
	svc2, _ := newApprovalServiceOnDB(t, path, fake, false)
	if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
		t.Fatal(err)
	}
	_ = svc1.CancelRun(ctx, rootID)
	fake.releaseAll()
	if run, err := store.GetRun(ctx, rootID); err != nil || run.Status != domain.RunInterrupted {
		t.Fatalf("root run = %+v err=%v, want interrupted", run, err)
	}

	handle, err := svc2.ResumeRun(ctx, rootID)
	if err != nil {
		t.Fatalf("ResumeRun after committed tool turn: %v", err)
	}
	events := drain(t, handle)
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("terminal = %q, want completed (%+v)", events[len(events)-1].Type, events)
	}
	if got := fake.callsCount(); got != 3 {
		t.Fatalf("provider calls = %d, want 3 (tool turn + crashed stream + resumed answer)", got)
	}
	msgs, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	toolResults, answers := 0, 0
	for _, m := range msgs {
		for _, part := range m.Content {
			if part.Type == "tool_result" {
				toolResults++
			}
			if part.Type == "text" && strings.Contains(part.Text, "answer after resume") {
				answers++
			}
		}
	}
	if toolResults != 1 {
		t.Fatalf("tool_result turns = %d, want exactly 1 (executed once, never replayed)", toolResults)
	}
	if answers != 1 {
		t.Fatalf("resumed answers = %d, want 1", answers)
	}
}
