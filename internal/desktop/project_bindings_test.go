package desktop_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newProjectBindings(t *testing.T) (*desktop.Service, string) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	docsDir := filepath.Join(t.TempDir(), "projects")
	svc := appsvc.New(store, appsvc.Config{ProjectDocsDir: docsDir})
	return desktop.NewService(svc), docsDir
}

// The project bindings seam covers the workspace cards (#178): CRUD with
// counts, instructions round-trip, and the document lifecycle.
func TestProjectBindingsEndToEnd(t *testing.T) {
	ctx := t.Context()
	bindings, _ := newProjectBindings(t)

	project, err := bindings.CreateProject(ctx, "Kantor")
	if err != nil || project.ID == "" || project.Name != "Kantor" {
		t.Fatalf("CreateProject = %+v (err %v)", project, err)
	}
	if _, err := bindings.CreateProject(ctx, "  "); err == nil {
		t.Fatal("blank project name accepted")
	}
	conv, err := bindings.CreateConversation(ctx, project.ID, "Chat kerja", "chat")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := bindings.UpdateProject(ctx, project.ID, "Kantor Baru", "", "Fokus Q3.")
	if err != nil || updated.Name != "Kantor Baru" || updated.Instructions != "Fokus Q3." {
		t.Fatalf("UpdateProject = %+v (err %v)", updated, err)
	}
	cards, err := bindings.ListProjects(ctx)
	if err != nil || len(cards) != 1 {
		t.Fatalf("ListProjects = %+v (err %v)", cards, err)
	}
	if cards[0].ConversationCount != 1 || cards[0].DocumentCount != 0 {
		t.Fatalf("card counts = %+v", cards[0])
	}
	got, err := bindings.GetProject(ctx, project.ID)
	if err != nil || got.Instructions != "Fokus Q3." {
		t.Fatalf("GetProject = %+v (err %v)", got, err)
	}

	src := filepath.Join(t.TempDir(), "roadmap.md")
	if err := os.WriteFile(src, []byte("# Roadmap\n\nRencana kantor kuartal tiga.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc, err := bindings.ImportProjectDocument(ctx, project.ID, src)
	if err != nil || doc.Status != "indexed" || doc.PartCount == 0 {
		t.Fatalf("ImportProjectDocument = %+v (err %v)", doc, err)
	}
	docs, err := bindings.ListProjectDocuments(ctx, project.ID)
	if err != nil || len(docs) != 1 {
		t.Fatalf("ListProjectDocuments = %+v (err %v)", docs, err)
	}
	again, err := bindings.ReindexProjectDocument(ctx, doc.ID)
	if err != nil || again.ID != doc.ID || again.Status != "indexed" {
		t.Fatalf("ReindexProjectDocument = %+v (err %v)", again, err)
	}
	if err := bindings.DeleteProjectDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}

	if err := bindings.DeleteProject(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	kept, err := bindings.GetConversation(ctx, conv.ID)
	if err != nil || kept.Conversation.ProjectID != domain.NoProjectID {
		t.Fatalf("chat after delete = %+v (err %v)", kept, err)
	}
}
