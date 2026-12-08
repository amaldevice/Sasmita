package appsvc

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// White-box: projectNoteLines is an internal helper feeding the run's context
// note. It stays metadata-light and silent outside a project.
func TestProjectNoteLinesInternal(t *testing.T) {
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
	svc := New(store, Config{Now: func() time.Time { return now }, ProjectDocsDir: filepath.Join(t.TempDir(), "projects")})
	ctx := t.Context()

	if lines := svc.projectNoteLines(ctx, ""); len(lines) != 0 {
		t.Fatalf("no-project lines = %q", lines)
	}
	if lines := svc.projectNoteLines(ctx, "missing"); len(lines) != 0 {
		t.Fatalf("missing-project lines = %q", lines)
	}
	project, err := svc.CreateProject(ctx, "Kantor")
	if err != nil {
		t.Fatal(err)
	}
	if bare := svc.projectNoteLines(ctx, project.ID); len(bare) != 1 || bare[0] != "Kantor" {
		t.Fatalf("bare lines = %q", bare)
	}
	if _, err := svc.UpdateProject(ctx, project.ID, "Kantor", "", "Fokus Q3."); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(t.TempDir(), "roadmap.md")
	if err := os.WriteFile(src, []byte("# Roadmap\n\nRencana kantor.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ImportProjectDocument(ctx, project.ID, src); err != nil {
		t.Fatal(err)
	}
	lines := svc.projectNoteLines(ctx, project.ID)
	if len(lines) != 2 {
		t.Fatalf("lines = %q", lines)
	}
	if lines[0] != "Kantor — Fokus Q3." {
		t.Fatalf("brief = %q", lines[0])
	}
	if want := "reference docs (1): roadmap.md (indexed)"; lines[1] != want {
		t.Fatalf("docs = %q, want %q", lines[1], want)
	}
}
