package repositories_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam: CommitFinishedSection writes a done section and its task progress
// together, guarded by the durable drafting state and run. Once the task
// settles, the same commit is rejected with ErrIllegalTransition and nothing
// is written.
func TestCommitFinishedSectionAtomic(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()

	task := &domain.GenerationTask{
		ID: "task-commit", Title: "Commit report",
		Status: domain.GenerationDrafting, OutlineApproved: true,
		BudgetTokens: 1000, CurrentRunID: "run-1",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "Intro"}},
		Sections: []domain.ReportSection{{
			ID: "s-commit", TaskID: "task-commit", OutlineID: "o1", Position: 1, Title: "Intro",
			State: domain.SectionDrafting, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}

	section := task.Sections[0]
	section.State = domain.SectionDone
	section.Content = "finished body"
	section.ArtifactID = "art1"
	progress := repositories.GenerationProgress{
		UsedTokens: 120, ArtifactIDs: []string{"art1"},
		References: []string{"1. Intro (art1)"}, ContinuitySummary: "summary",
	}
	if err := store.CommitFinishedSection(ctx, "task-commit", "run-1", &section, progress, now); err != nil {
		t.Fatalf("CommitFinishedSection: %v", err)
	}
	got, err := store.GetGenerationTask(ctx, "task-commit")
	if err != nil {
		t.Fatal(err)
	}
	if got.Sections[0].State != domain.SectionDone || got.Sections[0].Content != "finished body" {
		t.Fatalf("section = %+v, want done with content", got.Sections[0])
	}
	if got.UsedTokens != 120 || len(got.ArtifactIDs) != 1 || got.ContinuitySummary != "summary" {
		t.Fatalf("task progress not committed: %+v", got)
	}

	// A commit under the wrong run is rejected and writes nothing.
	section.Content = "stale write"
	if err := store.CommitFinishedSection(ctx, "task-commit", "run-2", &section, progress, now); err != domain.ErrIllegalTransition {
		t.Fatalf("wrong-run commit err = %v, want ErrIllegalTransition", err)
	}

	// Once the task settles, the commit is rejected and the section keeps
	// its durable state.
	if err := store.SettleGenerationTask(ctx, "task-commit", domain.GenerationDrafting, domain.GenerationPaused, "run-1", now); err != nil {
		t.Fatal(err)
	}
	stale := got.Sections[0]
	stale.Content = "abandoned write"
	staleProgress := progress
	staleProgress.UsedTokens = 999
	if err := store.CommitFinishedSection(ctx, "task-commit", "run-1", &stale, staleProgress, now); err != domain.ErrIllegalTransition {
		t.Fatalf("settled commit err = %v, want ErrIllegalTransition", err)
	}
	final, err := store.GetGenerationTask(ctx, "task-commit")
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].State != domain.SectionDone || final.Sections[0].Content != "finished body" {
		t.Fatalf("settled commit wrote through: %+v", final.Sections[0])
	}
	if final.UsedTokens != 120 {
		t.Fatalf("settled commit moved progress: %+v", final)
	}
}

// Seam: starting a drafting attempt inserts the run row and moves the task
// to drafting atomically. A rejected transition leaves no orphan queued run
// behind, and a second attempt from the same state is rejected.
func TestStartGenerationRunTxNoOrphan(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()

	task := &domain.GenerationTask{
		ID: "task-run-tx", Title: "Run tx",
		Status: domain.GenerationAwaitingOutline, BudgetTokens: 1000,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "Intro"}},
		Sections: []domain.ReportSection{{
			ID: "s-run-tx", TaskID: "task-run-tx", OutlineID: "o1", Position: 1, Title: "Intro",
			State: domain.SectionDrafting, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}

	countRuns := func() int {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM runs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	run := &domain.Run{
		ID: "run-tx-1", Status: domain.RunQueued,
		ModelRef: "m", ModeID: "penulisan", StartedAt: now,
	}
	if err := store.StartGenerationRunTx(ctx, run, task.ID, domain.GenerationAwaitingOutline, now); err != nil {
		t.Fatalf("StartGenerationRunTx: %v", err)
	}
	if countRuns() != 1 {
		t.Fatalf("runs = %d, want 1", countRuns())
	}
	got, err := store.GetGenerationTask(ctx, "task-run-tx")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != domain.GenerationDrafting || got.CurrentRunID != "run-tx-1" || !got.OutlineApproved {
		t.Fatalf("task = %+v, want drafting under run-tx-1 approved", got)
	}
	if got.Sections[0].State != domain.SectionQueued {
		t.Fatalf("in-flight section = %v, want reset to queued", got.Sections[0].State)
	}

	// A second attempt from the same (now stale) state is rejected and inserts
	// no run row.
	dup := &domain.Run{ID: "run-tx-2", Status: domain.RunQueued, ModelRef: "m", ModeID: "penulisan", StartedAt: now}
	if err := store.StartGenerationRunTx(ctx, dup, task.ID, domain.GenerationAwaitingOutline, now); err != domain.ErrIllegalTransition {
		t.Fatalf("duplicate start err = %v, want ErrIllegalTransition", err)
	}
	if countRuns() != 1 {
		t.Fatalf("runs = %d after rejected start, want 1 (no orphan)", countRuns())
	}

	// An invalid transition never touches the runs table either.
	bad := &domain.Run{ID: "run-tx-3", Status: domain.RunQueued, ModelRef: "m", ModeID: "penulisan", StartedAt: now}
	if err := store.StartGenerationRunTx(ctx, bad, task.ID, domain.GenerationCompleted, now); err != domain.ErrIllegalTransition {
		t.Fatalf("bad-from start err = %v, want ErrIllegalTransition", err)
	}
	if countRuns() != 1 {
		t.Fatalf("runs = %d after invalid start, want 1 (no orphan)", countRuns())
	}
}
