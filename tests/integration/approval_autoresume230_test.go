package integration_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// textOnlyProvider230 answers every streamed turn with plain text and counts
// streams, so a resume that re-Authorizes the in-flight turn without calling
// the model for it streams exactly once (the next turn).
type textOnlyProvider230 struct{ calls int }

func (*textOnlyProvider230) Name() string { return "text-230" }
func (p *textOnlyProvider230) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "Jawaban setelah keputusan."})
	return nil
}

func countEvents230(events []domain.RunEvent, typ string) int {
	n := 0
	for _, ev := range events {
		if ev.Type == typ {
			n++
		}
	}
	return n
}

// #230: Allow on the card of an interrupted run auto-resumes from the root
// run. A fresh service over the same store has no live waiter, so resolving
// must start the new attempt itself and return its handle — no separate
// ResumeRun/Continue. The recorded decision is reused at replay without
// asking again and without streaming the model for the in-flight turn.
func TestSeam1InterruptedApprovalAllowAutoResumes230(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc1, store := newApprovalService(t, path, &twoTurnApprovalProvider{})
	h1, _, approval := startUntilApproval(t, svc1)
	originalID := h1.RunID
	_ = h1

	provider2 := &textOnlyProvider230{}
	svc2, _ := newApprovalServiceOnDB(t, path, provider2, false)
	if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
		t.Fatal(err)
	}
	run, err := store.GetRun(ctx, originalID)
	if err != nil || run.Status != domain.RunInterrupted {
		t.Fatalf("run after restart = %+v (err %v), want interrupted", run, err)
	}

	handle, err := svc2.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if handle == nil {
		t.Fatal("ResolveApproval on interrupted run returned no resumed handle, want auto-resume")
	}
	if handle.RunID == originalID {
		t.Fatalf("auto-resumed handle reuses original run id %q, want a new attempt", originalID)
	}
	events := drain(t, handle)
	if countEvents230(events, domain.EventToolExecuted) != 1 {
		t.Fatalf("tool.executed count in %+v, want exactly 1", events)
	}
	if countEvents230(events, domain.EventApprovalRequired) != 0 {
		t.Fatalf("resume asked for the same approval again: %+v", events)
	}
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("terminal event = %q, want completed (%+v)", events[len(events)-1].Type, events)
	}
	if provider2.calls != 1 {
		t.Fatalf("model streamed %d times on resume, want 1 (final turn only, not the in-flight turn)", provider2.calls)
	}

	resumed, err := store.GetRun(ctx, handle.RunID)
	if err != nil || resumed.OriginalRunID != originalID || resumed.Status != domain.RunCompleted {
		t.Fatalf("resumed run = %+v (err %v), want completed attempt of %s", resumed, err, originalID)
	}
	original, err := store.GetRun(ctx, originalID)
	if err != nil || original.Status != domain.RunInterrupted {
		t.Fatalf("original run = %+v (err %v), want still interrupted (root identity preserved)", original, err)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil || stored.Status != domain.ApprovalResolved || stored.Decision != domain.ApprovalAllowOnce {
		t.Fatalf("stored approval = %+v (err %v)", stored, err)
	}

	msgs, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	var sawToolResult, sawFinal bool
	for _, m := range msgs {
		for _, part := range m.Content {
			if part.Type == "tool_result" {
				sawToolResult = true
			}
			if part.Type == "text" && strings.Contains(part.Text, "Jawaban setelah keputusan") {
				sawFinal = true
			}
		}
	}
	if !sawToolResult || !sawFinal {
		t.Fatalf("canonical history missing tool result or final answer: %+v", msgs)
	}
}

// #230: Deny on the card of an interrupted run auto-resumes too: the denied
// tool result is produced at replay, the tool never executes, and the model
// answers on the new attempt's stream.
func TestSeam1InterruptedApprovalDenyAutoResumes230(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc1, store := newApprovalService(t, path, &twoTurnApprovalProvider{})
	h1, _, approval := startUntilApproval(t, svc1)
	originalID := h1.RunID
	_ = h1

	provider2 := &textOnlyProvider230{}
	svc2, _ := newApprovalServiceOnDB(t, path, provider2, false)
	if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
		t.Fatal(err)
	}

	handle, err := svc2.ResolveApproval(ctx, approval.ID, domain.ApprovalDeny, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval(deny): %v", err)
	}
	if handle == nil || handle.RunID == originalID {
		t.Fatalf("deny handle = %+v, want new attempt handle", handle)
	}
	events := drain(t, handle)
	if countEvents230(events, domain.EventToolDenied) != 1 {
		t.Fatalf("tool.denied count in %+v, want exactly 1", events)
	}
	if countEvents230(events, domain.EventToolExecuted) != 0 {
		t.Fatalf("denied call executed: %+v", events)
	}
	if events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("terminal event = %q, want completed (%+v)", events[len(events)-1].Type, events)
	}
	if provider2.calls != 1 {
		t.Fatalf("model streamed %d times on resume, want 1 (final turn only)", provider2.calls)
	}

	msgs, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	var deniedResult string
	for _, m := range msgs {
		for _, part := range m.Content {
			if part.Type == "tool_result" {
				deniedResult = part.Text
				var decoded struct {
					Content string `json:"content"`
					IsError bool   `json:"is_error"`
				}
				_ = json.Unmarshal(part.Raw, &decoded)
				if decoded.Content != "" {
					deniedResult = decoded.Content
				}
			}
		}
	}
	if !strings.Contains(strings.ToLower(deniedResult), "denied") {
		t.Fatalf("canonical tool result after deny = %q, want a denied result", deniedResult)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil || stored.Decision != domain.ApprovalDeny {
		t.Fatalf("stored approval = %+v (err %v)", stored, err)
	}
}

// #230: a live waiter keeps the old behavior — resolving wakes the running
// attempt on its existing stream and must NOT start a second attempt.
func TestSeam1LiveApprovalResolveDoesNotAutoResume230(t *testing.T) {
	ctx := context.Background()
	svc, _ := newApprovalService(t, filepath.Join(t.TempDir(), "sasmita.db"), &approvalProvider{})
	h, _, approval := startUntilApproval(t, svc)

	handle, err := svc.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if handle != nil {
		t.Fatalf("live resolve started a new attempt %q, want nil (existing stream continues)", handle.RunID)
	}
	events := drain(t, h)
	if countEvents230(events, domain.EventToolExecuted) != 1 || events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("live run events = %+v", events)
	}
}
