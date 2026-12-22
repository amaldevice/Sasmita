package appsvc_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// ctxGateProvider blocks until its context is cancelled, like a real
// provider that honors cancellation mid-stream.
type ctxGateProvider struct {
	started   chan struct{}
	sawCancel chan struct{}
	once      sync.Once
}

func (p *ctxGateProvider) Name() string { return "ctx-gate-report" }

func (p *ctxGateProvider) Stream(ctx context.Context, _ model.StreamRequest, _ func(model.StreamEvent)) error {
	p.once.Do(func() { close(p.started) })
	<-ctx.Done()
	close(p.sawCancel)
	return ctx.Err()
}

// errReportProvider fails every stream immediately.
type errReportProvider struct{}

func (errReportProvider) Name() string { return "err-report" }

func (errReportProvider) Stream(context.Context, model.StreamRequest, func(model.StreamEvent)) error {
	return errors.New("provider boom")
}

func waitRunFinal(t *testing.T, store *repositories.Store, runID string) domain.Run {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, err := store.GetRun(context.Background(), runID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status.Terminal() || got.Status == domain.RunInterrupted {
			return *got
		}
		if time.Now().After(deadline) {
			t.Fatalf("run %s leaked without a final status (status=%v)", runID, got.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func isTerminalEvent(typ string) bool {
	switch typ {
	case domain.EventRunCompleted, domain.EventRunFailed, domain.EventRunCancelled, domain.EventRunInterrupted:
		return true
	}
	return false
}

// drainStreamOnce drains a generation handle's stream and fails unless the
// channel closes with exactly one terminal event.
func drainStreamOnce(t *testing.T, h interface{ Events() <-chan domain.RunEvent }) []domain.RunEvent {
	t.Helper()
	done := make(chan []domain.RunEvent, 1)
	go func() {
		var events []domain.RunEvent
		for ev := range h.Events() {
			events = append(events, ev)
		}
		done <- events
	}()
	select {
	case events := <-done:
		terminal := 0
		for _, ev := range events {
			if isTerminalEvent(ev.Type) {
				terminal++
			}
		}
		if terminal != 1 {
			t.Fatalf("stream closed with %d terminal events, want exactly 1 (events=%v)", terminal, eventTypes(events))
		}
		return events
	case <-time.After(5 * time.Second):
		t.Fatal("stream never closed (leaked run exit)")
		return nil
	}
}

// drainStreamClosed drains a generation handle's stream and fails unless the
// channel closes within the deadline. It does not require a terminal event:
// a run that already reached a terminal state (interrupted) only closes the
// stream (#272).
func drainStreamClosed(t *testing.T, h interface{ Events() <-chan domain.RunEvent }) []domain.RunEvent {
	t.Helper()
	done := make(chan []domain.RunEvent, 1)
	go func() {
		var events []domain.RunEvent
		for ev := range h.Events() {
			events = append(events, ev)
		}
		done <- events
	}()
	select {
	case events := <-done:
		return events
	case <-time.After(5 * time.Second):
		t.Fatal("stream never closed (leaked run exit)")
		return nil
	}
}

func eventTypes(events []domain.RunEvent) []string {
	out := make([]string, len(events))
	for i, ev := range events {
		out[i] = ev.Type
	}
	return out
}

func terminalType(events []domain.RunEvent) string {
	for _, ev := range events {
		if isTerminalEvent(ev.Type) {
			return ev.Type
		}
	}
	return ""
}

// Seam (bug 5): deleting a drafting Report cancels the provider context, the
// run reaches a final status, and its stream is closed exactly once.
func TestGenerationDeleteWhileDraftingCancelsProvider(t *testing.T) {
	p := &ctxGateProvider{started: make(chan struct{}), sawCancel: make(chan struct{})}
	store, svc := newReportTestService(t, p)
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Delete me",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := handle.Task.ID
	gen, err := svc.ApproveOutline(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.started:
	case <-time.After(5 * time.Second):
		t.Fatal("provider never started")
	}
	if err := svc.DeleteGenerationTask(ctx, taskID); err != nil {
		t.Fatalf("DeleteGenerationTask: %v", err)
	}
	select {
	case <-p.sawCancel:
	case <-time.After(5 * time.Second):
		t.Fatal("provider context was not cancelled by delete")
	}
	run := waitRunFinal(t, store, gen.RunID)
	if run.Status != domain.RunCancelled {
		t.Fatalf("run status = %v, want cancelled after delete", run.Status)
	}
	events := drainStreamOnce(t, gen)
	if terminalType(events) != domain.EventRunCancelled {
		t.Fatalf("terminal event = %q, want run.cancelled (events=%v)", terminalType(events), eventTypes(events))
	}
	if _, err := svc.GetGenerationTask(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetGenerationTask(deleted) err = %v, want ErrNotFound", err)
	}
}

// Seam (bug 5): a provider that ignores cancellation and still returns text
// after the delete must not write any section or task back.
func TestGenerationDeleteProviderIgnoresCancelReturnsText(t *testing.T) {
	p := newGatedCallProvider([]string{"late body"}, []error{nil})
	store, svc := newReportTestService(t, p)
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Delete me too",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := handle.Task.ID
	gen, err := svc.ApproveOutline(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	p.waitStarted(t, 0)

	if err := svc.DeleteGenerationTask(ctx, taskID); err != nil {
		t.Fatalf("DeleteGenerationTask: %v", err)
	}
	// The provider ignores the cancellation and returns its text anyway.
	close(p.release[0])

	run := waitRunFinal(t, store, gen.RunID)
	if run.Status != domain.RunCancelled {
		t.Fatalf("run status = %v, want cancelled after delete", run.Status)
	}
	drainStreamOnce(t, gen)
	if _, err := svc.GetGenerationTask(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleted task resurrected (err=%v)", err)
	}
	if tasks, err := svc.ListAllGenerationTasks(ctx); err != nil || len(tasks) != 0 {
		t.Fatalf("tasks after delete = %v (err %v), want none written back", tasks, err)
	}
}

// Seam: deleting a paused or completed Report still succeeds and has no
// effect on another Report's run.
func TestGenerationDeletePausedAndCompletedReport(t *testing.T) {
	ctx := context.Background()

	t.Run("paused delete leaves other run alone", func(t *testing.T) {
		p := newGatedCallProvider([]string{"stale body", "other body"}, []error{nil, nil})
		store, svc := newReportTestService(t, p)
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title:   "Paused victim",
			Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		victimID := handle.Task.ID
		victim, err := svc.ApproveOutline(ctx, victimID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 0)
		if err := svc.PauseGeneration(ctx, victimID); err != nil {
			t.Fatal(err)
		}

		otherHandle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title:   "Other report",
			Outline: []domain.OutlineItem{{ID: "o1", Title: "B"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		otherID := otherHandle.Task.ID
		other, err := svc.ApproveOutline(ctx, otherID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 1)

		if err := svc.DeleteGenerationTask(ctx, victimID); err != nil {
			t.Fatalf("delete paused: %v", err)
		}
		if _, err := svc.GetGenerationTask(ctx, victimID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("paused task after delete err = %v, want ErrNotFound", err)
		}
		// The other report is still drafting under its own run.
		cur, err := svc.GetGenerationTask(ctx, otherID)
		if err != nil {
			t.Fatal(err)
		}
		if cur.Status != domain.GenerationDrafting || cur.CurrentRunID != other.RunID {
			t.Fatalf("other task disturbed by paused delete: status=%v run=%q want %q", cur.Status, cur.CurrentRunID, other.RunID)
		}

		close(p.release[0])
		if run := waitRunFinal(t, store, victim.RunID); run.Status != domain.RunCancelled {
			t.Fatalf("victim run = %v, want cancelled", run.Status)
		}
		drainStreamOnce(t, victim)

		close(p.release[1])
		done := waitForTaskStatus(t, svc, otherID, domain.GenerationCompleted)
		if done.Sections[0].Content != "other body" {
			t.Fatalf("other section = %q, want %q", done.Sections[0].Content, "other body")
		}
		drainStreamOnce(t, other)
	})

	t.Run("completed delete succeeds and keeps run completed", func(t *testing.T) {
		store, svc := newReportTestService(t, scriptReportProvider{text: "body text"})
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title:   "Finished",
			Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		taskID := handle.Task.ID
		gen, err := svc.ApproveOutline(ctx, taskID)
		if err != nil {
			t.Fatal(err)
		}
		waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)
		drainStreamOnce(t, gen)

		if err := svc.DeleteGenerationTask(ctx, taskID); err != nil {
			t.Fatalf("delete completed: %v", err)
		}
		if _, err := svc.GetGenerationTask(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("completed task after delete err = %v, want ErrNotFound", err)
		}
		run, err := store.GetRun(ctx, gen.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != domain.RunCompleted {
			t.Fatalf("completed run after delete = %v, want still completed", run.Status)
		}
	})

	t.Run("delete missing task is not found", func(t *testing.T) {
		_, svc := newReportTestService(t, scriptReportProvider{text: "x"})
		if err := svc.DeleteGenerationTask(ctx, "no-such-task"); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("delete missing err = %v, want ErrNotFound", err)
		}
	})
}

// Seam: delete racing resume leaves no run without a final status, and no
// resurrected task. Two ordered scenarios (resume-wins and delete-wins) are
// driven by gates so the ordering is deterministic, not a probabilistic loop.
func TestGenerationDeleteConcurrentResumeLeavesNoLeakedRun(t *testing.T) {
	ctx := context.Background()

	t.Run("resume wins then delete", func(t *testing.T) {
		p := newGatedCallProvider([]string{"old body", "new body"}, []error{nil, nil})
		store, svc := newReportTestService(t, p)
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title:   "Race",
			Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		taskID := handle.Task.ID
		first, err := svc.ApproveOutline(ctx, taskID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 0)
		if err := svc.PauseGeneration(ctx, taskID); err != nil {
			t.Fatal(err)
		}
		// Resume completes first; the resumed run is now active.
		resumed, err := svc.ResumeGeneration(ctx, taskID)
		if err != nil {
			t.Fatalf("ResumeGeneration: %v", err)
		}
		// Then delete lands while the resumed run is still drafting.
		if err := svc.DeleteGenerationTask(ctx, taskID); err != nil {
			t.Fatalf("DeleteGenerationTask: %v", err)
		}
		if _, err := svc.GetGenerationTask(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("task after race err = %v, want ErrNotFound (no resurrection)", err)
		}
		close(p.release[0])
		close(p.release[1])
		waitRunFinal(t, store, first.RunID)
		drainStreamOnce(t, first)
		waitRunFinal(t, store, resumed.RunID)
		drainStreamOnce(t, resumed)
	})

	t.Run("delete wins then resume", func(t *testing.T) {
		p := newGatedCallProvider([]string{"old body"}, []error{nil})
		store, svc := newReportTestService(t, p)
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title:   "Race",
			Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		taskID := handle.Task.ID
		first, err := svc.ApproveOutline(ctx, taskID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 0)
		if err := svc.PauseGeneration(ctx, taskID); err != nil {
			t.Fatal(err)
		}
		// Delete completes first; the task is gone.
		if err := svc.DeleteGenerationTask(ctx, taskID); err != nil {
			t.Fatalf("DeleteGenerationTask: %v", err)
		}
		// Resume now fails without creating an orphaned run row.
		if _, err := svc.ResumeGeneration(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("ResumeGeneration after delete err = %v, want ErrNotFound", err)
		}
		if _, err := svc.GetGenerationTask(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("task after race err = %v, want ErrNotFound", err)
		}
		close(p.release[0])
		waitRunFinal(t, store, first.RunID)
		drainStreamOnce(t, first)
	})
}

// Seam: deleting a Report never deletes its linked conversation.
func TestGenerationDeleteKeepsLinkedConversation(t *testing.T) {
	p := newGatedCallProvider([]string{"body"}, []error{nil})
	store, svc := newReportTestService(t, p)
	ctx := context.Background()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	conv := &domain.Conversation{ID: "conv-272", Title: "Chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: conv.ID,
		Title:          "Linked",
		Outline:        []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	taskID := handle.Task.ID
	gen, err := svc.ApproveOutline(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	p.waitStarted(t, 0)
	if err := svc.DeleteGenerationTask(ctx, taskID); err != nil {
		t.Fatalf("DeleteGenerationTask: %v", err)
	}
	close(p.release[0])
	waitRunFinal(t, store, gen.RunID)
	drainStreamOnce(t, gen)
	if _, err := store.GetConversation(ctx, conv.ID); err != nil {
		t.Fatalf("linked conversation was deleted with the report: %v", err)
	}
	if _, err := svc.GetGenerationTask(ctx, taskID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("task after delete err = %v, want ErrNotFound", err)
	}
}

// Enumerates the run exit paths reachable through the public seam and asserts
// each one closes the stream exactly once. Paths needing store-level faults
// (Preparing/Running update failure, artifact-create failure, commit-guard
// TOCTOU) share the same failGeneration/finishGenerationRun funnel covered
// here; they have no deterministic public-seam trigger.
func TestGenerationRunExitPathsCloseStreamExactlyOnce(t *testing.T) {
	ctx := context.Background()

	t.Run("completed", func(t *testing.T) {
		store, svc := newReportTestService(t, scriptReportProvider{text: "body text"})
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit completed", Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		events := drainStreamOnce(t, gen)
		if terminalType(events) != domain.EventRunCompleted {
			t.Fatalf("terminal = %q, want run.completed", terminalType(events))
		}
		if run := waitRunFinal(t, store, gen.RunID); run.Status != domain.RunCompleted {
			t.Fatalf("run = %v, want completed", run.Status)
		}
	})

	t.Run("provider error fails", func(t *testing.T) {
		store, svc := newReportTestService(t, errReportProvider{})
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit failed", Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		events := drainStreamOnce(t, gen)
		if terminalType(events) != domain.EventRunFailed {
			t.Fatalf("terminal = %q, want run.failed", terminalType(events))
		}
		if run := waitRunFinal(t, store, gen.RunID); run.Status != domain.RunFailed {
			t.Fatalf("run = %v, want failed", run.Status)
		}
	})

	t.Run("empty provider body fails", func(t *testing.T) {
		store, svc := newReportTestService(t, scriptReportProvider{text: ""})
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit empty", Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		events := drainStreamOnce(t, gen)
		if terminalType(events) != domain.EventRunFailed {
			t.Fatalf("terminal = %q, want run.failed", terminalType(events))
		}
		if run := waitRunFinal(t, store, gen.RunID); run.Status != domain.RunFailed {
			t.Fatalf("run = %v, want failed", run.Status)
		}
	})

	t.Run("budget exhausted pauses and completes run", func(t *testing.T) {
		store, svc := newReportTestService(t, scriptReportProvider{text: "body text"})
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit budget", BudgetTokens: 1,
			Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		events := drainStreamOnce(t, gen)
		if terminalType(events) != domain.EventRunCompleted {
			t.Fatalf("terminal = %q, want run.completed (budget-paused run)", terminalType(events))
		}
		if run := waitRunFinal(t, store, gen.RunID); run.Status != domain.RunCompleted {
			t.Fatalf("run = %v, want completed", run.Status)
		}
		task := waitForTaskStatus(t, svc, handle.Task.ID, domain.GenerationPaused)
		if len(task.Sections) != 1 || task.Sections[0].State != domain.SectionQueued {
			t.Fatalf("sections = %+v, want queued after budget pause", task.Sections)
		}
	})

	t.Run("pause mid-provider stops cancelled", func(t *testing.T) {
		p := newGatedCallProvider([]string{"body text"}, []error{nil})
		store, svc := newReportTestService(t, p)
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit paused", Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 0)
		if err := svc.PauseGeneration(ctx, handle.Task.ID); err != nil {
			t.Fatal(err)
		}
		close(p.release[0])
		events := drainStreamOnce(t, gen)
		if terminalType(events) != domain.EventRunCancelled {
			t.Fatalf("terminal = %q, want run.cancelled", terminalType(events))
		}
		if run := waitRunFinal(t, store, gen.RunID); run.Status != domain.RunCancelled {
			t.Fatalf("run = %v, want cancelled", run.Status)
		}
	})

	t.Run("interrupted row mid-provider only closes stream", func(t *testing.T) {
		p := newGatedCallProvider([]string{"late body"}, []error{nil})
		store, svc := newReportTestService(t, p)
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit interrupted", Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 0)
		now := time.Now()
		if err := store.UpdateRunStatus(ctx, gen.RunID, domain.RunInterrupted, &now); err != nil {
			t.Fatalf("interrupt run row: %v", err)
		}
		close(p.release[0])
		streamed := drainStreamClosed(t, gen)
		// #272: the interrupted run already has its terminal state; the funnel
		// must close the stream without appending a second terminal event.
		for _, ev := range streamed {
			if isTerminalEvent(ev.Type) {
				t.Fatalf("interrupted run streamed terminal event %q, want stream closed with no extra terminal (events=%v)", ev.Type, eventTypes(streamed))
			}
		}
		run, err := store.GetRun(ctx, gen.RunID)
		if err != nil {
			t.Fatal(err)
		}
		if run.Status != domain.RunInterrupted {
			t.Fatalf("run = %v, want still interrupted (funnel must not overwrite)", run.Status)
		}
		// The persisted event log has no extra terminal event either.
		persisted, err := store.ListRunEvents(ctx, gen.RunID)
		if err != nil {
			t.Fatal(err)
		}
		terminal := 0
		for _, ev := range persisted {
			if isTerminalEvent(ev.Type) {
				terminal++
			}
		}
		if terminal != 0 {
			t.Fatalf("interrupted run persisted %d terminal events, want 0 extra (events=%v)", terminal, eventTypes(persisted))
		}
		task, err := svc.GetGenerationTask(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		if len(task.Sections) != 1 || task.Sections[0].State == domain.SectionDone {
			t.Fatalf("section was committed by interrupted run: %+v", task.Sections)
		}
	})

	t.Run("task vanishes via store mid-provider closes stream", func(t *testing.T) {
		// Bypassing the service delete (which cancels the context) reaches
		// the post-provider live-task check with a live context: the exit
		// that used to return bare without a final status or stream close.
		p := newGatedCallProvider([]string{"late body"}, []error{nil})
		store, svc := newReportTestService(t, p)
		handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
			Title: "Exit vanished", Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		})
		if err != nil {
			t.Fatal(err)
		}
		gen, err := svc.ApproveOutline(ctx, handle.Task.ID)
		if err != nil {
			t.Fatal(err)
		}
		p.waitStarted(t, 0)
		if err := store.DeleteGenerationTask(ctx, handle.Task.ID); err != nil {
			t.Fatal(err)
		}
		close(p.release[0])
		events := drainStreamOnce(t, gen)
		if terminalType(events) != domain.EventRunCancelled {
			t.Fatalf("terminal = %q, want run.cancelled", terminalType(events))
		}
		if run := waitRunFinal(t, store, gen.RunID); run.Status != domain.RunCancelled {
			t.Fatalf("run = %v, want cancelled", run.Status)
		}
	})
}
