package appsvc_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newSkillService(t *testing.T) (*appsvc.Service, string) {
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
	svc := appsvc.New(repositories.New(db), appsvc.Config{})
	return svc, home
}

func writeHomeSkill(t *testing.T, home, name, desc string) {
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

func TestSkillSaveGetDeleteRoundTrip(t *testing.T) {
	svc, home := newSkillService(t)
	ctx := t.Context()

	saved, err := svc.SaveSkill(ctx, "helper", "---\nname: helper\ndescription: Helps out.\n---\nDo things.\n")
	if err != nil {
		t.Fatalf("SaveSkill = %v", err)
	}
	if saved.Name != "helper" || saved.Body != "Do things." {
		t.Fatalf("saved = %+v", saved)
	}

	got, err := svc.GetSkill(ctx, "helper")
	if err != nil {
		t.Fatalf("GetSkill = %v", err)
	}
	if got.Dir == "" || got.Source != "user-sasmita" {
		t.Fatalf("entry = %+v", got)
	}

	report, err := svc.ListSkills(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := report.Skills["helper"]; !ok {
		t.Fatalf("report = %+v", report.Skills)
	}

	if err := svc.DeleteSkill(ctx, "helper"); err != nil {
		t.Fatalf("DeleteSkill = %v", err)
	}
	if _, err := svc.GetSkill(ctx, "helper"); err == nil {
		t.Fatal("deleted skill should be unknown")
	}
	_ = home
}

func TestSkillSaveRejectsBadName(t *testing.T) {
	svc, _ := newSkillService(t)
	ctx := t.Context()
	for _, name := range []string{"", "Bad Name!", "-lead", "a--b", "with space"} {
		if _, err := svc.SaveSkill(ctx, name, "---\nname: x\ndescription: y.\n---\nB.\n"); err == nil {
			t.Fatalf("SaveSkill(%q) should fail", name)
		}
	}
	if _, err := svc.SaveSkill(ctx, "mismatch", "---\nname: other\ndescription: y.\n---\nB.\n"); err == nil {
		t.Fatal("name/frontmatter mismatch should fail")
	}
}

func TestSkillSettingsAndTrust(t *testing.T) {
	svc, home := newSkillService(t)
	ctx := t.Context()

	settings, err := svc.GetSkillSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if settings.IncludeGlobalAgents || len(settings.TrustedRoots) != 0 {
		t.Fatalf("defaults = %+v", settings)
	}

	if err := svc.SetSkillsIncludeGlobalAgents(ctx, true); err != nil {
		t.Fatal(err)
	}
	settings, _ = svc.GetSkillSettings(ctx)
	if !settings.IncludeGlobalAgents {
		t.Fatal("toggle should persist")
	}

	// Untrusted project trees stay hidden but reported.
	projRoot := t.TempDir()
	projSkills := filepath.Join(projRoot, ".sasmita", "skills", "ext")
	if err := os.MkdirAll(projSkills, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\nname: ext\ndescription: External.\n---\nE.\n"
	if err := os.WriteFile(filepath.Join(projSkills, "SKILL.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateProject(ctx, "P"); err != nil {
		t.Fatal(err)
	}
	projects, err := svc.ListProjects(ctx)
	if err != nil || len(projects) == 0 {
		t.Fatalf("projects = %v %v", projects, err)
	}
	// Wire the project root via update; rootURI uses the file scheme.
	if _, err := svc.UpdateProject(ctx, projects[0].ID, "P", "file://"+projRoot, ""); err != nil {
		t.Fatal(err)
	}
	writeHomeSkill(t, home, "own", "Mine.")

	report, err := svc.ListSkills(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := report.Skills["ext"]; ok {
		t.Fatal("untrusted project skill must stay hidden")
	}
	if _, ok := report.Skills["own"]; !ok {
		t.Fatal("user skill must list")
	}
	if len(report.NeedsTrust) != 1 {
		t.Fatalf("NeedsTrust = %v", report.NeedsTrust)
	}

	if err := svc.TrustSkillRoot(ctx, projRoot); err != nil {
		t.Fatal(err)
	}
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["ext"]; !ok {
		t.Fatal("trusted project skill must list")
	}
	if err := svc.UntrustSkillRoot(ctx, projRoot); err != nil {
		t.Fatal(err)
	}
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["ext"]; ok {
		t.Fatal("untrusted skill must hide again")
	}

	if err := svc.TrustSkillRoot(ctx, "relative/path"); err == nil {
		t.Fatal("relative trust root should fail")
	}
	if err := svc.DeleteSkill(ctx, "ext"); err == nil {
		// ext is hidden now; deleting unknown fails either way.
		t.Fatal("deleting an unlisted skill should fail")
	}
}

// The scan is memoized per roots signature: a skill appearing on disk inside
// the TTL stays invisible until a service mutation (save/delete/toggle)
// invalidates the cache, which is what keeps the drawer instant.
func TestListSkillsCacheInvalidatesOnMutations(t *testing.T) {
	svc, home := newSkillService(t)
	ctx := t.Context()

	writeHomeSkill(t, home, "own", "Mine.")
	report, err := svc.ListSkills(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := report.Skills["own"]; !ok {
		t.Fatal("user skill must list")
	}

	// On-disk addition inside the TTL is served from cache.
	writeHomeSkill(t, home, "ghost", "Sneaky.")
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["ghost"]; ok {
		t.Fatal("cached scan should not see the on-disk addition yet")
	}

	// SaveSkill invalidates: both the saved pack and the on-disk one list.
	if _, err := svc.SaveSkill(ctx, "fresh", "---\nname: fresh\ndescription: New.\n---\nB.\n"); err != nil {
		t.Fatal(err)
	}
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["fresh"]; !ok {
		t.Fatal("saved skill must list immediately")
	}
	if _, ok := report.Skills["ghost"]; !ok {
		t.Fatal("on-disk skill must list after invalidation")
	}

	// DeleteSkill invalidates too.
	if err := svc.DeleteSkill(ctx, "fresh"); err != nil {
		t.Fatal(err)
	}
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["fresh"]; ok {
		t.Fatal("deleted skill must disappear immediately")
	}

	// The global-source toggle changes the roots signature.
	agentsSkill := filepath.Join(home, ".agents", "skills", "shared")
	if err := os.MkdirAll(agentsSkill, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\nname: shared\ndescription: Shared.\n---\nS.\n"
	if err := os.WriteFile(filepath.Join(agentsSkill, "SKILL.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["shared"]; ok {
		t.Fatal("global tree must stay hidden while the toggle is off")
	}
	if err := svc.SetSkillsIncludeGlobalAgents(ctx, true); err != nil {
		t.Fatal(err)
	}
	report, _ = svc.ListSkills(ctx)
	if _, ok := report.Skills["shared"]; !ok {
		t.Fatal("global skill must list after toggling on")
	}
}
