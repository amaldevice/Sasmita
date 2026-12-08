package appsvc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newSkillNoteService(t *testing.T) (*Service, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return New(repositories.New(db), Config{}), home
}

func writeHomeSkillNote(t *testing.T, home, name, desc string) {
	t.Helper()
	dir := filepath.Join(home, ".sasmita", "skills", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\nname: " + name + "\ndescription: " + desc + "\n---\nBody.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func writePack(t *testing.T, dir, name, front, body string) {
	t.Helper()
	skillDir := filepath.Join(dir, name)
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\n" + front + "---\n" + body
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSkillNoteLinesCatalogAndActivation(t *testing.T) {
	svc, home := newSkillNoteService(t)
	ctx := t.Context()
	writeHomeSkillNote(t, home, "helper", "Helps out.")

	lines := svc.skillNoteLines(ctx, "", nil, nil)
	if len(lines) != 1 || !strings.Contains(lines[0], "available_skills: helper — Helps out.") {
		t.Fatalf("catalog = %v", lines)
	}

	// Unknown names are ignored; known names activate with content.
	lines = svc.skillNoteLines(ctx, "", nil, []string{"helper", "ghost"})
	if len(lines) != 2 {
		t.Fatalf("lines = %v", lines)
	}
	if !strings.Contains(lines[1], `<skill_content name="helper">`) || !strings.Contains(lines[1], "Body.") {
		t.Fatalf("content = %q", lines[1])
	}

	// Mode skills union with request skills.
	lines = svc.skillNoteLines(ctx, "", []string{"helper"}, nil)
	if len(lines) != 2 || !strings.Contains(lines[1], "helper") {
		t.Fatalf("mode union = %v", lines)
	}
}

func TestSkillNoteLinesHideDisabledAndInternal(t *testing.T) {
	svc, home := newSkillNoteService(t)
	ctx := t.Context()
	userSkills := filepath.Join(home, ".sasmita", "skills")
	writePack(t, userSkills, "quiet", "name: quiet\ndescription: Shy.\ndisable-model-invocation: true\n", "Q.")
	writePack(t, userSkills, "inner", "name: inner\ndescription: Inside.\nmetadata:\n  internal: true\n", "I.")

	lines := svc.skillNoteLines(ctx, "", nil, nil)
	if len(lines) != 0 {
		t.Fatalf("catalog should be empty, got %v", lines)
	}

	// Explicit activation still works for model-hidden skills.
	lines = svc.skillNoteLines(ctx, "", nil, []string{"quiet"})
	if len(lines) != 1 || !strings.Contains(lines[0], `<skill_content name="quiet">`) {
		t.Fatalf("explicit activation = %v", lines)
	}
}

func TestSkillNoteLinesProjectIsolation(t *testing.T) {
	svc, home := newSkillNoteService(t)
	ctx := t.Context()
	writeHomeSkillNote(t, home, "own", "Mine.")

	projA := t.TempDir()
	writePack(t, filepath.Join(projA, ".sasmita", "skills"), "asec", "name: asec\ndescription: A secret.\n", "A.")
	projB := t.TempDir()
	writePack(t, filepath.Join(projB, ".sasmita", "skills"), "bsec", "name: bsec\ndescription: B secret.\n", "B.")
	if err := svc.TrustSkillRoot(ctx, projA); err != nil {
		t.Fatal(err)
	}
	if err := svc.TrustSkillRoot(ctx, projB); err != nil {
		t.Fatal(err)
	}
	proj, err := svc.CreateProject(ctx, "PA")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.UpdateProject(ctx, proj.ID, "PA", "file://"+projA, ""); err != nil {
		t.Fatal(err)
	}

	lines := svc.skillNoteLines(ctx, proj.ID, nil, []string{"asec", "bsec", "own"})
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "asec") || !strings.Contains(joined, "own") {
		t.Fatalf("visible skills missing: %v", lines)
	}
	if strings.Contains(joined, "bsec") {
		t.Fatalf("other project skill leaked: %v", lines)
	}
}
