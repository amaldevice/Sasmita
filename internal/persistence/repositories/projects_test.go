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

func openProjectsDB(t *testing.T) (*repositories.Store, time.Time) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "projects.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	return repositories.New(db), now
}

// UpdateProject renames and stores instructions/root URI round-trip.
func TestUpdateProjectStoresNameInstructionsAndRootURI(t *testing.T) {
	ctx := context.Background()
	store, now := openProjectsDB(t)
	if err := store.CreateProject(ctx, newTestProject("p1", "Work", now)); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateProject(ctx, "p1", "Kantor", "file:///tmp/kerja", "Fokus Q3.", now); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetProject(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "Kantor" || got.RootURI != "file:///tmp/kerja" || got.Instructions != "Fokus Q3." {
		t.Fatalf("project = %+v", got)
	}
	listed, err := store.ListProjects(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Instructions != "Fokus Q3." {
		t.Fatalf("list = %+v", listed)
	}
	if err := store.UpdateProject(ctx, "p1", "   ", "", "", now); err != domain.ErrInvalidArgument {
		t.Fatalf("blank name err = %v", err)
	}
	if err := store.UpdateProject(ctx, "missing", "X", "", "", now); err != domain.ErrNotFound {
		t.Fatalf("missing err = %v", err)
	}
}

// DeleteProject preserves chats (reassigned to NoProjectID) while dropping the
// project row, its documents and its FTS index rows.
func TestDeleteProjectPreservesChatsAndDropsDocs(t *testing.T) {
	ctx := context.Background()
	store, now := openProjectsDB(t)
	if err := store.CreateProject(ctx, newTestProject("p1", "Work", now)); err != nil {
		t.Fatal(err)
	}
	conv := &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Chat", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	doc := repositories.ProjectDocument{
		ID: "doc-1", ProjectID: "p1", RelPath: "notes.md", Format: "md",
		Title: "notes", Status: repositories.ProjectDocIndexed,
		IndexedAt: now, CreatedAt: now, UpdatedAt: now,
	}
	if err := store.UpsertProjectDocument(ctx, doc); err != nil {
		t.Fatal(err)
	}
	chunks := []repositories.ProjectDocChunk{
		{PartIndex: 1, Anchor: "Intro", Heading: "H", Content: "kantor quarterly roadmap planning"},
	}
	if err := store.ReplaceProjectDocChunks(ctx, doc.ID, doc.ProjectID, chunks, now); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteProject(ctx, "p1", now); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetProject(ctx, "p1"); err != domain.ErrNotFound {
		t.Fatalf("project err = %v", err)
	}
	kept, err := store.GetConversation(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if kept.ProjectID != domain.NoProjectID {
		t.Fatalf("conversation project = %q, want reassigned", kept.ProjectID)
	}
	msgs, err := store.ListMessages(ctx, "c1", 0)
	_ = msgs
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetProjectDocument(ctx, "doc-1"); err != domain.ErrNotFound {
		t.Fatalf("document err = %v", err)
	}
	hits, err := store.SearchProjectDocs(ctx, "p1", "kantor", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("stale FTS hits = %+v", hits)
	}
	if n, err := store.CountProjectConversations(ctx, "p1"); err != nil || n != 0 {
		t.Fatalf("conv count = %d, %v", n, err)
	}
	if err := store.DeleteProject(ctx, "p1", now); err != domain.ErrNotFound {
		t.Fatalf("second delete err = %v", err)
	}
	if err := store.DeleteProject(ctx, domain.NoProjectID, now); err != domain.ErrInvalidArgument {
		t.Fatalf("sentinel delete err = %v", err)
	}
}

// Counts feed the project cards (#178): chats per project and docs per project.
func TestProjectCountsFeedCards(t *testing.T) {
	ctx := context.Background()
	store, now := openProjectsDB(t)
	if err := store.CreateProject(ctx, newTestProject("p1", "Work", now)); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"c1", "c2"} {
		if err := store.CreateConversation(ctx, &domain.Conversation{
			ID: id, ProjectID: "p1", Title: id, ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.UpsertProjectDocument(ctx, repositories.ProjectDocument{
		ID: "doc-1", ProjectID: "p1", RelPath: "a.md", Format: "md",
		Title: "a", Status: repositories.ProjectDocIndexed,
		IndexedAt: now, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	convs, err := store.CountProjectConversations(ctx, "p1")
	if err != nil || convs != 2 {
		t.Fatalf("convs = %d, %v", convs, err)
	}
	docs, err := store.CountProjectDocuments(ctx, "p1")
	if err != nil || docs != 1 {
		t.Fatalf("docs = %d, %v", docs, err)
	}
}
