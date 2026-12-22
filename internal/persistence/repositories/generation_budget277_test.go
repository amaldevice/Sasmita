package repositories_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
)

// Seam (#277, bug 10): concurrent ExtendGenerationBudget calls on a paused
// task are all reflected in the stored total, and only budget_tokens and
// updated_at are written — other columns (artifact marker, used tokens,
// continuity summary, current run) survive untouched.
func TestExtendGenerationBudgetAtomicKeepsOtherColumns277(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	task := &domain.GenerationTask{
		ID: "task-budget", Title: "Budget",
		Status: domain.GenerationPaused, OutlineApproved: true,
		BudgetTokens: 10_000, UsedTokens: 77, ContinuitySummary: "keep",
		CurrentRunID: "run-keep", ArtifactIDs: []string{"export:winner"},
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections: []domain.ReportSection{{
			ID: "task-budget-s1", TaskID: "task-budget", OutlineID: "o1", Position: 1, Title: "A",
			State: domain.SectionDone, Content: "body", CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}

	const calls = 20
	const delta = int64(100)
	start := make(chan struct{})
	type result struct {
		task *domain.GenerationTask
		err  error
	}
	results := make(chan result, calls)
	var wg sync.WaitGroup
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			got, err := store.ExtendGenerationBudget(ctx, "task-budget", delta, 128_000, now)
			results <- result{got, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	var succeeded int64
	for r := range results {
		if r.err != nil {
			t.Fatalf("ExtendGenerationBudget: %v", r.err)
		}
		succeeded++
		if r.task.BudgetTokens < 10_000 || r.task.BudgetTokens > 128_000 {
			t.Fatalf("returned budget %d out of range", r.task.BudgetTokens)
		}
	}
	final, err := store.GetGenerationTask(ctx, "task-budget")
	if err != nil {
		t.Fatal(err)
	}
	want := int64(10_000) + succeeded*delta
	if final.BudgetTokens != want {
		t.Fatalf("stored budget = %d, want %d", final.BudgetTokens, want)
	}
	if final.UsedTokens != 77 || final.ContinuitySummary != "keep" || final.CurrentRunID != "run-keep" {
		t.Fatalf("other columns rewritten: used=%d summary=%q run=%q",
			final.UsedTokens, final.ContinuitySummary, final.CurrentRunID)
	}
	if len(final.ArtifactIDs) != 1 || final.ArtifactIDs[0] != "export:winner" {
		t.Fatalf("artifact list rewritten: %v", final.ArtifactIDs)
	}
}

// Seam (#277): the cap holds under concurrency, invalid status and non-positive
// deltas are rejected without a write, and a missing task is ErrNotFound.
func TestExtendGenerationBudgetGuards277(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	for _, status := range []domain.GenerationStatus{
		domain.GenerationAwaitingOutline, domain.GenerationDrafting,
		domain.GenerationCompleted, domain.GenerationCancelled,
	} {
		id := "task-" + string(status)
		task := &domain.GenerationTask{
			ID: id, Title: "Guard", Status: status, OutlineApproved: true,
			BudgetTokens: 5000, CreatedAt: now, UpdatedAt: now,
		}
		if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
			t.Fatal(err)
		}
		if _, err := store.ExtendGenerationBudget(ctx, id, 100, 128_000, now); !errors.Is(err, domain.ErrIllegalTransition) {
			t.Fatalf("status %s: err = %v, want ErrIllegalTransition", status, err)
		}
		got, err := store.GetGenerationTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.BudgetTokens != 5000 {
			t.Fatalf("status %s: budget changed to %d", status, got.BudgetTokens)
		}
	}
	if _, err := store.ExtendGenerationBudget(ctx, "task-missing", 100, 128_000, now); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("missing task err = %v, want ErrNotFound", err)
	}
	paused := &domain.GenerationTask{
		ID: "task-paused", Title: "Paused", Status: domain.GenerationPaused,
		OutlineApproved: true, BudgetTokens: 128_000 - 250, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, paused, now); err != nil {
		t.Fatal(err)
	}
	for _, delta := range []int64{0, -1} {
		if _, err := store.ExtendGenerationBudget(ctx, "task-paused", delta, 128_000, now); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("delta %d: err = %v, want ErrInvalidArgument", delta, err)
		}
	}
	// Concurrent additions near the cap: the stored value is exactly the cap.
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			if _, err := store.ExtendGenerationBudget(ctx, "task-paused", 100, 128_000, now); err != nil {
				t.Errorf("ExtendGenerationBudget near cap: %v", err)
			}
		}()
	}
	close(start)
	wg.Wait()
	got, err := store.GetGenerationTask(ctx, "task-paused")
	if err != nil {
		t.Fatal(err)
	}
	if got.BudgetTokens != 128_000 {
		t.Fatalf("capped budget = %d, want 128000", got.BudgetTokens)
	}
}
