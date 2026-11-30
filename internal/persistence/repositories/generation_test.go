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

// Seam: a generation task and its sections are durable across a reopened
// database, and a finished section keeps its content and artifact ID. The
// report never relies on in-memory state for completed work.
func TestGenerationTaskAndSectionsSurviveReopen(t *testing.T) {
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
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Report chat", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	task := &domain.GenerationTask{
		ID: "task-1", ConversationID: "c1", Title: "Quarterly report",
		Status: domain.GenerationAwaitingOutline, BudgetTokens: 12_000,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "Introduction", Requirements: "set context"}},
		Sections: []domain.ReportSection{{
			ID: "s1", TaskID: "task-1", OutlineID: "o1", Position: 1, Title: "Introduction",
			Requirements: "set context", State: domain.SectionQueued, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatalf("CreateGenerationTaskTx: %v", err)
	}

	// Reopen: a fresh handle is what startup recovery sees after a crash.
	db2, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	store2 := repositories.New(db2)
	got, err := store2.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatalf("GetGenerationTask: %v", err)
	}
	if got.Status != domain.GenerationAwaitingOutline || len(got.Sections) != 1 ||
		got.Sections[0].State != domain.SectionQueued || got.BudgetTokens != 12_000 {
		t.Fatalf("reloaded task = %+v", got)
	}

	section := got.Sections[0]
	section.State = domain.SectionDrafting
	if err := store2.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("UpdateGenerationSection(drafting): %v", err)
	}
	section.State = domain.SectionDone
	section.Content = "The introduction body."
	section.ArtifactID = "report-task-1-s1"
	if err := store2.UpdateGenerationSection(ctx, &section); err != nil {
		t.Fatalf("UpdateGenerationSection: %v", err)
	}
	got.CurrentRunID = "run-1"
	if err := store2.UpdateGenerationTask(ctx, got); err != nil {
		t.Fatalf("UpdateGenerationTask: %v", err)
	}

	final, err := store2.GetGenerationTask(ctx, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(final.Sections) != 1 || final.Sections[0].State != domain.SectionDone ||
		final.Sections[0].Content != "The introduction body." || final.Sections[0].ArtifactID != "report-task-1-s1" {
		t.Fatalf("finished section was not durable: %+v", final.Sections)
	}
	byRun, err := store2.FindGenerationTaskByRun(ctx, "run-1")
	if err != nil || byRun == nil || byRun.ID != "task-1" {
		t.Fatalf("FindGenerationTaskByRun = %+v (err %v)", byRun, err)
	}
	listed, err := store2.ListGenerationTasks(ctx, "c1")
	if err != nil || len(listed) != 1 || listed[0].ID != "task-1" {
		t.Fatalf("ListGenerationTasks = %+v (err %v)", listed, err)
	}
}
