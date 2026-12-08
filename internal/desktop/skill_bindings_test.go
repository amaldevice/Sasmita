package desktop_test

import (
	"testing"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"path/filepath"
)

func newSkillBindings(t *testing.T) *desktop.Service {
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
	return desktop.NewService(appsvc.New(repositories.New(db), appsvc.Config{}))
}

// The skill bindings cover the "/" picker, drawer and settings (#179): list
// summaries without bodies, full get, save/delete round-trip, and the source
// toggle plus trust gate.
func TestSkillBindingsEndToEnd(t *testing.T) {
	ctx := t.Context()
	bindings := newSkillBindings(t)

	saved, err := bindings.SaveSkill(ctx, "helper", "---\nname: helper\ndescription: Helps out.\n---\nDo things.\n")
	if err != nil || saved.Name != "helper" || saved.Body != "Do things." {
		t.Fatalf("SaveSkill = %+v (err %v)", saved, err)
	}
	if _, err := bindings.SaveSkill(ctx, "Bad Name!", "---\nname: x\ndescription: y.\n---\nB.\n"); err == nil {
		t.Fatal("bad skill name accepted")
	}

	list, err := bindings.ListSkills(ctx)
	if err != nil || len(list.Skills) != 1 {
		t.Fatalf("ListSkills = %+v (err %v)", list, err)
	}
	if list.Skills[0].Name != "helper" || list.Skills[0].Description != "Helps out." {
		t.Fatalf("summary = %+v", list.Skills[0])
	}

	got, err := bindings.GetSkill(ctx, "helper")
	if err != nil || got.Body != "Do things." || got.Source != "user-sasmita" {
		t.Fatalf("GetSkill = %+v (err %v)", got, err)
	}

	settings, err := bindings.GetSkillSettings(ctx)
	if err != nil || settings.IncludeGlobalAgents || len(settings.TrustedRoots) != 0 {
		t.Fatalf("settings = %+v (err %v)", settings, err)
	}
	if err := bindings.SetSkillsIncludeGlobalAgents(ctx, true); err != nil {
		t.Fatal(err)
	}
	settings, _ = bindings.GetSkillSettings(ctx)
	if !settings.IncludeGlobalAgents {
		t.Fatal("toggle did not persist")
	}

	root := t.TempDir()
	if err := bindings.TrustSkillRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	settings, _ = bindings.GetSkillSettings(ctx)
	if len(settings.TrustedRoots) != 1 {
		t.Fatalf("trusted = %+v", settings)
	}
	if err := bindings.UntrustSkillRoot(ctx, root); err != nil {
		t.Fatal(err)
	}
	if err := bindings.TrustSkillRoot(ctx, "relative/path"); err == nil {
		t.Fatal("relative trust root accepted")
	}

	if err := bindings.DeleteSkill(ctx, "helper"); err != nil {
		t.Fatal(err)
	}
	if _, err := bindings.GetSkill(ctx, "helper"); err == nil {
		t.Fatal("deleted skill still resolves")
	}
}
