package repositories_test

import (
	"context"
	"errors"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// Seam (#271): every run-owned write (begin section, reset to queued,
// commit finished section, complete task, fail task) is rejected for a run
// that is not the task's current owner, without changing a single row. The
// owning run's writes still succeed.
//
// Bug 4 note: there is no deterministic Go-level reproduction through the
// public appsvc seam — the post-provider live-task check in
// executeGeneration returns before failGeneration for a non-owner, and the
// pre-provider begin path has no interleave hook. failGeneration's own bug
// was passing task.CurrentRunID as the expected run, which made the
// repository guard compare the new owner against itself. This test pins the
// guard failGeneration now relies on: settle-to-failed tied to the stale
// run's own ID must be rejected and leave the successor's task untouched.
func TestRunOwnedWritesRejectedForNonOwner(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)

	task := &domain.GenerationTask{
		ID: "task-own", ConversationID: "c1", Title: "Report",
		Status: domain.GenerationDrafting, OutlineApproved: true,
		CurrentRunID: "run-new", BudgetTokens: 10_000, UsedTokens: 7,
		Outline:   []domain.OutlineItem{{ID: "o1", Title: "Section"}},
		Sections:  []domain.ReportSection{{ID: "task-own-s1", TaskID: "task-own", OutlineID: "o1", Position: 1, Title: "Section", State: domain.SectionDrafting, Content: "successor body", CreatedAt: now, UpdatedAt: now}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatalf("CreateGenerationTaskTx: %v", err)
	}

	snapshot := func() domain.GenerationTask {
		t.Helper()
		got, err := store.GetGenerationTask(ctx, "task-own")
		if err != nil {
			t.Fatal(err)
		}
		return *got
	}
	assertUnchanged := func(before domain.GenerationTask) {
		t.Helper()
		after := snapshot()
		if after.Status != before.Status || after.CurrentRunID != before.CurrentRunID ||
			after.UsedTokens != before.UsedTokens || len(after.Sections) != len(before.Sections) {
			t.Fatalf("task row changed by non-owner write:\nbefore %+v\n after %+v", before, after)
		}
		for i := range before.Sections {
			if after.Sections[i] != before.Sections[i] {
				t.Fatalf("section %d changed by non-owner write:\nbefore %+v\n after %+v", i, before.Sections[i], after.Sections[i])
			}
		}
	}

	section := task.Sections[0]

	// Begin section (queued -> drafting shape) from the stale run.
	before := snapshot()
	begin := section
	begin.State = domain.SectionDrafting
	begin.Content = "stale begin"
	if err := store.BeginGenerationSection(ctx, "task-own", "run-old", &begin); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("non-owner BeginGenerationSection = %v, want ErrIllegalTransition", err)
	}
	assertUnchanged(before)

	// Reset drafting sections from the stale run (bug 3 write).
	if err := store.ResetDraftingSectionsForRun(ctx, "task-own", "run-old", now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("non-owner ResetDraftingSectionsForRun = %v, want ErrIllegalTransition", err)
	}
	assertUnchanged(before)

	// Commit a finished section from the stale run.
	commit := section
	commit.State = domain.SectionDone
	commit.Content = "stale commit"
	progress := repositories.GenerationProgress{UsedDelta: 999, ArtifactIDs: []string{"stale"}, ContinuitySummary: "stale"}
	if err := store.CommitFinishedSection(ctx, "task-own", "run-old", &commit, progress, now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("non-owner CommitFinishedSection = %v, want ErrIllegalTransition", err)
	}
	assertUnchanged(before)

	// Complete the task from the stale run.
	if err := store.CompleteGenerationTaskForRun(ctx, "task-own", "run-old", domain.GenerationDrafting, now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("non-owner CompleteGenerationTaskForRun = %v, want ErrIllegalTransition", err)
	}
	assertUnchanged(before)

	// Fail the task tied to the stale run's own ID (bug 4 guard).
	if err := store.SettleGenerationTask(ctx, "task-own", domain.GenerationDrafting, domain.GenerationFailed, "run-old", now); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("non-owner fail settle = %v, want ErrIllegalTransition", err)
	}
	assertUnchanged(before)

	// The owning run can still reset, begin again, commit and complete.
	if err := store.ResetDraftingSectionsForRun(ctx, "task-own", "run-new", now); err != nil {
		t.Fatalf("owner ResetDraftingSectionsForRun: %v", err)
	}
	owned := snapshot().Sections[0]
	if owned.State != domain.SectionQueued {
		t.Fatalf("owner reset left section %v, want queued", owned.State)
	}
	owned.State = domain.SectionDrafting
	if err := store.BeginGenerationSection(ctx, "task-own", "run-new", &owned); err != nil {
		t.Fatalf("owner BeginGenerationSection: %v", err)
	}
	done := owned
	done.State = domain.SectionDone
	done.Content = "owner body"
	ownerProgress := repositories.GenerationProgress{UsedDelta: 42, ArtifactIDs: []string{"art"}, ContinuitySummary: "ok"}
	if err := store.CommitFinishedSection(ctx, "task-own", "run-new", &done, ownerProgress, now); err != nil {
		t.Fatalf("owner CommitFinishedSection: %v", err)
	}
	if err := store.CompleteGenerationTaskForRun(ctx, "task-own", "run-new", domain.GenerationDrafting, now); err != nil {
		t.Fatalf("owner CompleteGenerationTaskForRun: %v", err)
	}
	final := snapshot()
	if final.Status != domain.GenerationCompleted || final.Sections[0].State != domain.SectionDone ||
		final.Sections[0].Content != "owner body" || final.UsedTokens != 49 { // stored 7 + delta 42 (#273)
		t.Fatalf("final task = %+v, want owner-completed", final)
	}

	// The user's edit path stays separate: UpdateGenerationSection still
	// writes finished-section revisions without any run identity (#276 will
	// add its version check there, not in the run path).
	revised := final.Sections[0]
	revised.Content = "writer revision"
	revised.Version++
	if err := store.UpdateGenerationSection(ctx, &revised); err != nil {
		t.Fatalf("edit-path UpdateGenerationSection: %v", err)
	}
	if got := snapshot(); got.Sections[0].Content != "writer revision" {
		t.Fatalf("edit revision not persisted: %+v", got.Sections[0])
	}
}
