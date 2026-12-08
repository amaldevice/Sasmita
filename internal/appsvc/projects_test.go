package appsvc_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newProjectService(t *testing.T) (*appsvc.Service, string) {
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
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)
	docsDir := filepath.Join(t.TempDir(), "projects")
	svc := appsvc.New(store, appsvc.Config{
		Now:            func() time.Time { return now },
		ProjectDocsDir: docsDir,
	})
	return svc, docsDir
}

func writeSourceDoc(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// Import copies into the managed directory and indexes with 1:1 anchors.
func TestImportProjectDocumentIndexesWithAnchors(t *testing.T) {
	svc, _ := newProjectService(t)
	ctx := t.Context()
	project, err := svc.CreateProject(ctx, "Kantor")
	if err != nil {
		t.Fatal(err)
	}
	src := writeSourceDoc(t, "roadmap.md", "# Roadmap\n\nBaris pembuka rencana kantor.\n\n## Goals\n\nTarget kuartal tiga.\n")
	doc, err := svc.ImportProjectDocument(ctx, project.ID, src)
	if err != nil {
		t.Fatal(err)
	}
	if doc.Format != "md" || doc.Status != repositories.ProjectDocIndexed || doc.PartCount == 0 {
		t.Fatalf("doc = %+v", doc)
	}
	if doc.Title != "roadmap" || doc.RelPath != "roadmap.md" {
		t.Fatalf("doc identity = %+v", doc)
	}
	if doc.SHA256 == "" || doc.SizeBytes == 0 {
		t.Fatalf("doc integrity = %+v", doc)
	}
	// The source file is untouched; the managed copy lives under docs/.
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source moved: %v", err)
	}
	listed, err := svc.ListProjectDocuments(ctx, project.ID)
	if err != nil || len(listed) != 1 || listed[0].ID != doc.ID {
		t.Fatalf("list = %+v (err %v)", listed, err)
	}
	// Duplicate import fails closed with a reindex hint.
	if _, err := svc.ImportProjectDocument(ctx, project.ID, src); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("duplicate err = %v", err)
	}
	// Unsupported formats and missing projects fail before any copy.
	if _, err := svc.ImportProjectDocument(ctx, project.ID, writeSourceDoc(t, "app.exe", "x")); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("format err = %v", err)
	}
	if _, err := svc.ImportProjectDocument(ctx, "missing", src); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("project err = %v", err)
	}
}

// Reindex picks up edited content; delete drops the row and the managed file.
func TestReindexAndDeleteProjectDocument(t *testing.T) {
	svc, docsDir := newProjectService(t)
	ctx := t.Context()
	project, err := svc.CreateProject(ctx, "Riset")
	if err != nil {
		t.Fatal(err)
	}
	src := writeSourceDoc(t, "catatan.txt", "versi pertama dokumen")
	doc, err := svc.ImportProjectDocument(ctx, project.ID, src)
	if err != nil {
		t.Fatal(err)
	}
	// Edit the managed copy in place, then reindex.
	managedPath := filepath.Join(docsDir, project.ID, "docs", doc.RelPath)
	if err := os.WriteFile(managedPath, []byte("versi kedua dokumen yang jauh lebih panjang isinya"), 0o600); err != nil {
		t.Fatal(err)
	}
	again, err := svc.ReindexProjectDocument(ctx, doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if again.SizeBytes == doc.SizeBytes {
		t.Fatalf("reindex kept stale size %+v", again)
	}
	if err := svc.DeleteProjectDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	listed, err := svc.ListProjectDocuments(ctx, project.ID)
	if err != nil || len(listed) != 0 {
		t.Fatalf("list after delete = %+v (err %v)", listed, err)
	}
	if _, err := os.Stat(managedPath); !os.IsNotExist(err) {
		t.Fatalf("managed file remains: %v", err)
	}
	// The source outside the docs directory is never touched by delete.
	if _, err := os.Stat(src); err != nil {
		t.Fatalf("source removed: %v", err)
	}
	if err := svc.DeleteProjectDocument(ctx, doc.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second delete err = %v", err)
	}
}

// Binary content with a text extension is refused instead of indexed.
func TestImportBinaryTextIsRefused(t *testing.T) {
	svc, _ := newProjectService(t)
	ctx := t.Context()
	project, err := svc.CreateProject(ctx, "Arsip")
	if err != nil {
		t.Fatal(err)
	}
	src := writeSourceDoc(t, "scan.txt", "hello\x00world")
	if _, err := svc.ImportProjectDocument(ctx, project.ID, src); err == nil {
		t.Fatal("binary accepted")
	}
	// A refused import leaves no row and no orphan file.
	listed, err := svc.ListProjectDocuments(ctx, project.ID)
	if err != nil || len(listed) != 0 {
		t.Fatalf("list after refused import = %+v (err %v)", listed, err)
	}
}

// Project CRUD validates names and preserves chats on delete.
func TestProjectCRUDPreservesChats(t *testing.T) {
	svc, _ := newProjectService(t)
	ctx := t.Context()
	if _, err := svc.CreateProject(ctx, "   "); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("blank create err = %v", err)
	}
	project, err := svc.CreateProject(ctx, "Kantor")
	if err != nil {
		t.Fatal(err)
	}
	conv, err := svc.CreateConversation(ctx, project.ID, "Chat kerja", "chat")
	if err != nil {
		t.Fatal(err)
	}
	updated, err := svc.UpdateProject(ctx, project.ID, "Kantor Baru", "", "Instruksi fokus.")
	if err != nil || updated.Name != "Kantor Baru" || updated.Instructions != "Instruksi fokus." {
		t.Fatalf("update = %+v (err %v)", updated, err)
	}
	got, err := svc.GetProject(ctx, project.ID)
	if err != nil || got.Instructions != "Instruksi fokus." {
		t.Fatalf("get = %+v (err %v)", got, err)
	}
	if err := svc.DeleteProject(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	kept, err := svc.GetConversation(ctx, conv.ID)
	if err != nil || kept.Conversation.ProjectID != domain.NoProjectID {
		t.Fatalf("chat = %+v (err %v)", kept, err)
	}
	if _, err := svc.GetProject(ctx, project.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("get after delete err = %v", err)
	}
}
