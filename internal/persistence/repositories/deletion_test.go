package repositories_test

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func insertMirrorArtifact(t *testing.T, db *sql.DB, id string, now time.Time) {
	t.Helper()
	stamp := now.UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO artifacts(id, uri, runtime_version, source_kind, created_at, updated_at)
		VALUES(?,?,?,?,?,?)`, id, "artifact://"+id+"/", "test", "html", stamp, stamp); err != nil {
		t.Fatal(err)
	}
}

// Seam: DeleteConversation removes the bare section/export artifact IDs a
// Report stores (artifact_ids_json with "export:" tags, generation_sections
// artifact_id) while keeping artifacts still referenced elsewhere.
func TestDeletionCleansReportArtifacts(t *testing.T) {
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
	for _, id := range []string{"c1", "c2"} {
		if err := store.CreateConversation(ctx, &domain.Conversation{ID: id, ProjectID: "p1", Title: "Chat " + id, CreatedAt: now, UpdatedAt: now}); err != nil {
			t.Fatal(err)
		}
	}

	owned := &domain.GenerationTask{
		ID: "task-owned", ConversationID: "c1", Title: "Owned report",
		Status: domain.GenerationCompleted, BudgetTokens: 1000,
		Outline:     []domain.OutlineItem{{ID: "o1", Title: "Intro"}},
		ArtifactIDs: []string{"shared1", "export:export1"},
		Sections: []domain.ReportSection{{
			ID: "s-owned", TaskID: "task-owned", OutlineID: "o1", Position: 1, Title: "Intro",
			State: domain.SectionDone, Content: "body", ArtifactID: "section1", Version: 1,
			CreatedAt: now, UpdatedAt: now,
		}, {
			ID: "s-empty", TaskID: "task-owned", OutlineID: "o1", Position: 2, Title: "Empty",
			State: domain.SectionQueued, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, owned, now); err != nil {
		t.Fatal(err)
	}
	other := &domain.GenerationTask{
		ID: "task-other", ConversationID: "c2", Title: "Other report",
		Status: domain.GenerationCompleted, BudgetTokens: 1000,
		Outline:     []domain.OutlineItem{{ID: "o1", Title: "Intro"}},
		ArtifactIDs: []string{"shared1"},
		CreatedAt:   now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, other, now); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"shared1", "export1", "section1"} {
		insertMirrorArtifact(t, db, id, now)
	}

	cleanup, err := store.DeleteConversation(ctx, "c1")
	if err != nil {
		t.Fatalf("DeleteConversation: %v", err)
	}
	got := map[string]bool{}
	for _, id := range cleanup.ArtifactIDs {
		got[id] = true
	}
	for _, want := range []string{"export1", "section1"} {
		if !got[want] {
			t.Fatalf("cleanup.ArtifactIDs = %v, want %q removed", cleanup.ArtifactIDs, want)
		}
	}
	if got["shared1"] {
		t.Fatalf("cleanup.ArtifactIDs = %v, shared artifact must survive", cleanup.ArtifactIDs)
	}
	var remaining int
	if err := db.QueryRow(`SELECT COUNT(*) FROM artifacts WHERE id IN ('shared1','export1','section1')`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 1 {
		t.Fatalf("artifacts left = %d, want only shared1", remaining)
	}
}
