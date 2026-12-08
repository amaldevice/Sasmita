package appsvc

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newSkillToolService(t *testing.T) *Service {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return New(repositories.New(db), Config{EnableTools: true, EnableSkills: true})
}

func writeSeamSkill(t *testing.T, home, name string) {
	t.Helper()
	dir := filepath.Join(home, ".sasmita", "skills", name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\nname: " + name + "\ndescription: testing seam.\n---\nBody.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The seam is opt-in: skill tools only register when EnableSkills is set, so
// frozen tool lists in older tests stay unchanged.
func TestSkillToolsOptIn(t *testing.T) {
	with := newSkillToolService(t)
	for _, name := range []string{"activate_skill", "read_skill_resource"} {
		if _, ok := with.registry.Spec(name); !ok {
			t.Fatalf("tool %s missing with EnableSkills", name)
		}
	}
	t.Setenv("HOME", t.TempDir())
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	without := New(repositories.New(db), Config{EnableTools: true})
	for _, name := range []string{"activate_skill", "read_skill_resource"} {
		if _, ok := without.registry.Spec(name); ok {
			t.Fatalf("tool %s registered without EnableSkills", name)
		}
	}
}

// The seam reuses list visibility: user packs resolve outside projects,
// other projects' packs stay unknown.
func TestSkillSeamProjectIsolation(t *testing.T) {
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
	svc := New(repositories.New(db), Config{EnableTools: true, EnableSkills: true})
	writeSeamSkill(t, home, "own")

	projA := t.TempDir()
	writeSeamSkill(t, projA, "asec")
	projB := t.TempDir()
	ctx := context.Background()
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

	seam := &skillLookupSeam{svc: svc}
	if _, err := seam.GetSkill(ctx, "", "own"); err != nil {
		t.Fatalf("user skill should resolve: %v", err)
	}
	if _, err := seam.GetSkill(ctx, proj.ID, "asec"); err != nil {
		t.Fatalf("same-project skill should resolve: %v", err)
	}
	if _, err := seam.GetSkill(ctx, proj.ID, "bsec"); err == nil {
		t.Fatal("unknown skill should fail")
	}
	// A pack trusted under projA but requested from no project stays hidden.
	if _, err := seam.GetSkill(ctx, "", "asec"); err == nil {
		t.Fatal("project skill leaked outside its project")
	}
}
