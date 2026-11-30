package repositories_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"testing/quick"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newGenerationStateMachineStore(t *testing.T) (*repositories.Store, time.Time) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now().UTC()
	ctx := context.Background()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Report", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	return store, now
}

func seedGenerationTask(t *testing.T, store *repositories.Store, id string, status domain.GenerationStatus, sectionState domain.SectionState, now time.Time) {
	t.Helper()
	task := &domain.GenerationTask{
		ID: id, ConversationID: "c1", Title: "Report", Status: status,
		BudgetTokens: 10_000, CreatedAt: now, UpdatedAt: now,
		OutlineApproved: status != domain.GenerationAwaitingOutline,
		Sections: []domain.ReportSection{{
			ID: id + "-s1", TaskID: id, Position: 1, Title: "Section",
			State: sectionState, CreatedAt: now, UpdatedAt: now,
		}},
	}
	if err := store.CreateGenerationTaskTx(context.Background(), task, now); err != nil {
		t.Fatalf("CreateGenerationTaskTx: %v", err)
	}
}

func loadSection(t *testing.T, store *repositories.Store, taskID string) domain.ReportSection {
	t.Helper()
	task, err := store.GetGenerationTask(context.Background(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if len(task.Sections) != 1 {
		t.Fatalf("sections = %d, want 1", len(task.Sections))
	}
	return task.Sections[0]
}

// The section durability boundary refuses jumps that skip drafting and refuses
// attempts to undo committed work; only the declared graph is writable.
func TestGenerationSectionTransitionsRejectedAtRepositoryBoundary(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	seedGenerationTask(t, store, "task-1", domain.GenerationAwaitingOutline, domain.SectionQueued, now)
	section := loadSection(t, store, "task-1")

	illegal := section
	illegal.State = domain.SectionDone
	if err := store.UpdateGenerationSection(ctx, &illegal); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("queued -> done = %v, want ErrIllegalTransition", err)
	}
	illegal.State = domain.SectionApproved
	if err := store.UpdateGenerationSection(ctx, &illegal); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("queued -> approved = %v, want ErrIllegalTransition", err)
	}

	section.State = domain.SectionDrafting
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("queued -> drafting: %v", err)
	}
	illegal.State = domain.SectionApproved
	if err := store.UpdateGenerationSection(ctx, &illegal); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("drafting -> approved = %v, want ErrIllegalTransition", err)
	}

	section.State = domain.SectionDone
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("drafting -> done: %v", err)
	}
	illegal.State = domain.SectionQueued
	if err := store.UpdateGenerationSection(ctx, &illegal); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("done -> queued = %v, want ErrIllegalTransition", err)
	}
	// A revision writes a new version while staying "done"; approval is idempotent.
	section.Version = 2
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("done -> done revision: %v", err)
	}
	section.State = domain.SectionApproved
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("done -> approved: %v", err)
	}
	section.State = domain.SectionDone
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("approved -> done revision: %v", err)
	}
	if got := loadSection(t, store, "task-1"); got.State != domain.SectionDone || got.Version != 2 {
		t.Fatalf("final section = %+v", got)
	}
}

func TestGenerationStatusGuardedAtRepositoryBoundary(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	seedGenerationTask(t, store, "task-1", domain.GenerationAwaitingOutline, domain.SectionQueued, now)

	if err := store.UpdateGenerationStatus(ctx, "task-1", domain.GenerationAwaitingOutline, domain.GenerationCompleted, now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("awaiting_outline -> completed = %v, want ErrIllegalTransition", err)
	}
	if err := store.ApproveGenerationOutline(ctx, "task-1", "run-1", now); err != nil {
		t.Fatalf("ApproveGenerationOutline: %v", err)
	}
	// A second writer still claiming the old state must not overwrite the row.
	if err := store.UpdateGenerationStatus(ctx, "task-1", domain.GenerationAwaitingOutline, domain.GenerationDrafting, now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("stale status write = %v, want ErrIllegalTransition", err)
	}
	task, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil || task.Status != domain.GenerationDrafting {
		t.Fatalf("task status = %q (err %v), want drafting", task.Status, err)
	}
}

func TestCancelAndRecoveryResetDraftingSectionsAtomically(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	seedGenerationTask(t, store, "task-1", domain.GenerationAwaitingOutline, domain.SectionQueued, now)
	if err := store.ApproveGenerationOutline(ctx, "task-1", "run-1", now); err != nil {
		t.Fatalf("ApproveGenerationOutline: %v", err)
	}
	section := loadSection(t, store, "task-1")
	section.State = domain.SectionDrafting
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatal(err)
	}

	if err := store.SettleGenerationTask(ctx, "task-1", domain.GenerationDrafting, domain.GenerationCancelled, "run-1", now); err != nil {
		t.Fatalf("SettleGenerationTask: %v", err)
	}
	task, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.GenerationCancelled || task.Sections[0].State != domain.SectionQueued {
		t.Fatalf("cancelled task = %+v", task)
	}
	if err := store.SettleGenerationTask(ctx, "task-1", domain.GenerationDrafting, domain.GenerationPaused, "run-1", now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("stale settle = %v, want ErrIllegalTransition", err)
	}

	// A recoverable task with the wrong run token is not settled either.
	seedGenerationTask(t, store, "task-2", domain.GenerationDrafting, domain.SectionDrafting, now)
	if err := store.SettleGenerationTask(ctx, "task-2", domain.GenerationDrafting, domain.GenerationPaused, "other-run", now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("recover with wrong run token = %v, want ErrIllegalTransition", err)
	}
	if err := store.SettleGenerationTask(ctx, "task-2", domain.GenerationDrafting, domain.GenerationPaused, "", now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("recover without run token = %v, want ErrIllegalTransition", err)
	}
}

func TestResumePersistsSectionResetAndRun(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	// A paused task that still owns a drafting section is exactly the state a
	// crash can leave behind; resume must persist the reset, not just mutate a
	// copy that executeGeneration will reload away.
	seedGenerationTask(t, store, "task-1", domain.GenerationPaused, domain.SectionDrafting, now)
	task, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	task.CurrentRunID = "old-run"
	if err := store.UpdateGenerationTask(ctx, task); err != nil {
		t.Fatal(err)
	}

	if err := store.ResumeGenerationRun(ctx, "task-1", domain.GenerationPaused, "new-run", now); err != nil {
		t.Fatalf("ResumeGenerationRun: %v", err)
	}
	resumed, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if resumed.Status != domain.GenerationDrafting || resumed.CurrentRunID != "new-run" ||
		resumed.Sections[0].State != domain.SectionQueued {
		t.Fatalf("resumed task = %+v", resumed)
	}
	if err := store.ResumeGenerationRun(ctx, "task-1", domain.GenerationPaused, "newer-run", now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("stale resume = %v, want ErrIllegalTransition", err)
	}
}

func TestCompleteRequiresAllSectionsFinished(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	seedGenerationTask(t, store, "task-1", domain.GenerationDrafting, domain.SectionQueued, now)

	if err := store.CompleteGenerationTask(ctx, "task-1", domain.GenerationDrafting, now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("complete with unfinished section = %v, want ErrIllegalTransition", err)
	}
	section := loadSection(t, store, "task-1")
	section.State = domain.SectionDrafting
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatal(err)
	}
	section.State = domain.SectionDone
	if err := store.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteGenerationTask(ctx, "task-1", domain.GenerationDrafting, now); err != nil {
		t.Fatalf("CompleteGenerationTask: %v", err)
	}
	task, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil || task.Status != domain.GenerationCompleted {
		t.Fatalf("completed task = %+v (err %v)", task, err)
	}
}

func TestStaleInMemoryTaskCannotOverwriteStatus(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	seedGenerationTask(t, store, "task-1", domain.GenerationDrafting, domain.SectionQueued, now)
	stale, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	stale.CurrentRunID = "run-1"
	if err := store.UpdateGenerationTask(ctx, stale); err != nil {
		t.Fatal(err)
	}
	if err := store.SettleGenerationTask(ctx, "task-1", domain.GenerationDrafting, domain.GenerationPaused, "run-1", now); err != nil {
		t.Fatal(err)
	}
	stale.UsedTokens = 999 // progress from the abandoned goroutine
	if err := store.UpdateGenerationTask(ctx, stale); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("stale task write = %v, want ErrIllegalTransition", err)
	}
	fresh, err := store.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Status != domain.GenerationPaused || fresh.UsedTokens != 0 {
		t.Fatalf("stale write landed: %+v", fresh)
	}
	// Same-status progress writes remain allowed.
	fresh.UsedTokens = 5
	fresh.UpdatedAt = now.Add(time.Second)
	if err := store.UpdateGenerationTask(ctx, fresh); err != nil {
		t.Fatalf("fresh progress write: %v", err)
	}
}

// Randomized section-target pairs: the repository agrees with the declared
// transition table for every pair it is asked to persist.
func TestGenerationSectionBoundaryAgreesWithTransitionTable(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	states := []domain.SectionState{
		domain.SectionQueued, domain.SectionDrafting, domain.SectionDone, domain.SectionApproved,
	}
	legal := map[domain.SectionState]map[domain.SectionState]bool{
		domain.SectionQueued:   {domain.SectionDrafting: true},
		domain.SectionDrafting: {domain.SectionQueued: true, domain.SectionDone: true},
		domain.SectionDone:     {domain.SectionDone: true, domain.SectionApproved: true},
		domain.SectionApproved: {domain.SectionApproved: true, domain.SectionDone: true},
	}
	count := 0
	check := func(a, b uint8) bool {
		count++
		taskID := fmt.Sprintf("task-%d", count)
		from, to := states[int(a)%len(states)], states[int(b)%len(states)]
		seedGenerationTask(t, store, taskID, domain.GenerationDrafting, from, now)
		section := loadSection(t, store, taskID)
		section.State = to
		err := store.UpdateGenerationSection(ctx, &section)
		return legal[from][to] == (err == nil)
	}
	if err := quick.Check(check, &quick.Config{MaxCount: 32}); err != nil {
		t.Fatal(err)
	}
}
