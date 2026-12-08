package appsvc_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

type noopProvider struct{}

func (noopProvider) Name() string { return "noop" }
func (noopProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	return nil
}

// Seam: StartGeneration with an empty ConversationID creates a standalone
// Report (no chat, no hidden/system conversation) with an optional Project
// link, instead of rejecting the request.
func TestGenerationStandaloneStart(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	ctx := context.Background()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	var n int
	svc := appsvc.New(store, appsvc.Config{
		Provider: noopProvider{},
		Now:      func() time.Time { return now },
		NewID:    func() string { n++; return "id-" + string(rune('0'+n)) },
	})

	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:      "Standalone",
		ProjectID:  "p1",
		Outline:    []domain.OutlineItem{{ID: "o1", Title: "Overview"}},
		ModelRef:   "m",
		BudgetTokens: 1000,
	})
	if err != nil {
		t.Fatalf("StartGeneration(standalone): %v", err)
	}
	if handle.Task.ConversationID != "" || handle.Task.ProjectID != "p1" {
		t.Fatalf("task = %+v, want empty conversation and project p1", handle.Task)
	}
	got, err := svc.GetGenerationTask(ctx, handle.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.ConversationID != "" || got.ProjectID != "p1" || len(got.Sections) != 1 {
		t.Fatalf("stored task = %+v", got)
	}
	all, err := svc.ListAllGenerationTasks(ctx)
	if err != nil || len(all) != 1 || all[0].ID != handle.Task.ID {
		t.Fatalf("ListAllGenerationTasks = %+v (err %v)", all, err)
	}
	if err := svc.DeleteGenerationTask(ctx, handle.Task.ID); err != nil {
		t.Fatalf("DeleteGenerationTask: %v", err)
	}
	if _, err := svc.GetGenerationTask(ctx, handle.Task.ID); err != domain.ErrNotFound {
		t.Fatalf("GetGenerationTask(deleted) err = %v, want ErrNotFound", err)
	}
}
