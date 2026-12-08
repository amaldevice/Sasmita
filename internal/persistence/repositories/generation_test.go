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

// Seam: a standalone Report has no conversation (empty ConversationID means
// standalone) with an optional Project link. It is listed across all Reports,
// deletable on its own, and never leaks into a conversation's list.
func TestGenerationStandaloneLifecycle(t *testing.T) {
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

	conversationTask := &domain.GenerationTask{
		ID: "task-conv", ConversationID: "c1", ProjectID: "p1", Title: "Linked report",
		Status: domain.GenerationAwaitingOutline, BudgetTokens: 12_000,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "Introduction"}},
		Sections: []domain.ReportSection{{
			ID: "s-conv", TaskID: "task-conv", OutlineID: "o1", Position: 1, Title: "Introduction",
			State: domain.SectionQueued, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, conversationTask, now); err != nil {
		t.Fatalf("CreateGenerationTaskTx(conversation): %v", err)
	}

	standalone := &domain.GenerationTask{
		ID: "task-standalone", ConversationID: "", ProjectID: "p1", Title: "Standalone report",
		Status: domain.GenerationAwaitingOutline, BudgetTokens: 8_000,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "Overview"}},
		Sections: []domain.ReportSection{{
			ID: "s-alone", TaskID: "task-standalone", OutlineID: "o1", Position: 1, Title: "Overview",
			State: domain.SectionQueued, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now.Add(time.Hour),
	}
	if err := store.CreateGenerationTaskTx(ctx, standalone, now.Add(time.Hour)); err != nil {
		t.Fatalf("CreateGenerationTaskTx(standalone): %v", err)
	}

	got, err := store.GetGenerationTask(ctx, "task-standalone")
	if err != nil {
		t.Fatalf("GetGenerationTask(standalone): %v", err)
	}
	if got.ConversationID != "" || got.ProjectID != "p1" || len(got.Sections) != 1 {
		t.Fatalf("standalone roundtrip = %+v", got)
	}

	scoped, err := store.ListGenerationTasks(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	for _, task := range scoped {
		if task.ConversationID == "" {
			t.Fatalf("conversation list leaked standalone task: %+v", scoped)
		}
	}
	if len(scoped) != 1 || scoped[0].ID != "task-conv" {
		t.Fatalf("ListGenerationTasks(c1) = %+v", scoped)
	}

	all, err := store.ListAllGenerationTasks(ctx)
	if err != nil {
		t.Fatalf("ListAllGenerationTasks: %v", err)
	}
	if len(all) != 2 || all[0].ID != "task-standalone" || all[1].ID != "task-conv" {
		t.Fatalf("ListAllGenerationTasks = %+v, want standalone first (updated_at desc)", all)
	}

	if err := store.DeleteGenerationTask(ctx, "task-standalone"); err != nil {
		t.Fatalf("DeleteGenerationTask: %v", err)
	}
	if _, err := store.GetGenerationTask(ctx, "task-standalone"); err != domain.ErrNotFound {
		t.Fatalf("GetGenerationTask(deleted) err = %v, want ErrNotFound", err)
	}
	if _, err := store.GetConversation(ctx, "c1"); err != nil {
		t.Fatalf("delete must keep the conversation intact: %v", err)
	}
	rest, err := store.ListAllGenerationTasks(ctx)
	if err != nil || len(rest) != 1 || rest[0].ID != "task-conv" {
		t.Fatalf("ListAllGenerationTasks after delete = %+v (err %v)", rest, err)
	}
}
