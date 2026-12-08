package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, dir, name, front, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\n" + front + "---\n" + body
	if err := os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestScanPriorityProjectOverUser(t *testing.T) {
	base := t.TempDir()
	proj := filepath.Join(base, "proj", ".sasmita", "skills")
	user := filepath.Join(base, "home", ".sasmita", "skills")
	writeSkill(t, proj, "review", "name: review\ndescription: Project copy.\n", "P.")
	writeSkill(t, user, "review", "name: review\ndescription: User copy.\n", "U.")
	writeSkill(t, user, "helper", "name: helper\ndescription: Helps.\n", "H.")

	report := Scan(Roots{
		Projects:    []ProjectSkills{{Root: filepath.Join(base, "proj"), SasmitaDir: proj}},
		UserSasmita: user,
		IsTrusted:   func(string) bool { return true },
	})
	if len(report.NeedsTrust) != 0 {
		t.Fatalf("NeedsTrust = %v", report.NeedsTrust)
	}
	got := report.Skills["review"]
	if got.Description != "Project copy." || got.Source != SourceProjectSasmita {
		t.Fatalf("review = %+v", got.Skill)
	}
	if report.Skills["helper"].Source != SourceUserSasmita {
		t.Fatalf("helper = %+v", report.Skills["helper"].Skill)
	}
}

func TestScanSasmitaBeatsAgents(t *testing.T) {
	base := t.TempDir()
	sas := filepath.Join(base, "proj", ".sasmita", "skills")
	ag := filepath.Join(base, "proj", ".agents", "skills")
	writeSkill(t, sas, "dup", "name: dup\ndescription: Sasmita.\n", "S.")
	writeSkill(t, ag, "dup", "name: dup\ndescription: Agents.\n", "A.")

	report := Scan(Roots{
		Projects:  []ProjectSkills{{Root: filepath.Join(base, "proj"), SasmitaDir: sas, AgentsDir: ag}},
		IsTrusted: func(string) bool { return true },
	})
	if got := report.Skills["dup"]; got.Description != "Sasmita." || got.Source != SourceProjectSasmita {
		t.Fatalf("dup = %+v", got.Skill)
	}
}

func TestScanTrustGate(t *testing.T) {
	base := t.TempDir()
	proj := filepath.Join(base, "proj", ".sasmita", "skills")
	user := filepath.Join(base, "home", ".sasmita", "skills")
	writeSkill(t, proj, "ext", "name: ext\ndescription: External.\n", "E.")
	writeSkill(t, user, "own", "name: own\ndescription: Mine.\n", "M.")

	report := Scan(Roots{
		Projects:    []ProjectSkills{{Root: filepath.Join(base, "proj"), SasmitaDir: proj}},
		UserSasmita: user,
		IsTrusted:   nil,
	})
	if _, ok := report.Skills["ext"]; ok {
		t.Fatal("untrusted project skill must not load")
	}
	if _, ok := report.Skills["own"]; !ok {
		t.Fatal("user skill must load without trust")
	}
	if len(report.NeedsTrust) != 1 || !strings.HasSuffix(report.NeedsTrust[0], "proj") {
		t.Fatalf("NeedsTrust = %v", report.NeedsTrust)
	}
}

func TestScanSkipsVendorAndDepth(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "skills")
	writeSkill(t, filepath.Join(root, "node_modules", "evil"), "evil", "name: evil\ndescription: Bad.\n", "X.")
	deep := root
	for i := 0; i < 8; i++ {
		deep = filepath.Join(deep, "lvl")
	}
	writeSkill(t, deep, "deep", "name: deep\ndescription: Too deep.\n", "D.")
	writeSkill(t, root, "ok", "name: ok\ndescription: Fine.\n", "O.")

	report := Scan(Roots{UserSasmita: root})
	if _, ok := report.Skills["evil"]; ok {
		t.Fatal("node_modules must be skipped")
	}
	if _, ok := report.Skills["deep"]; ok {
		t.Fatal("over-deep skills must be skipped")
	}
	if _, ok := report.Skills["ok"]; !ok {
		t.Fatal("top-level skill must load")
	}
}

func TestScanBrokenFileWarns(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "skills")
	writeSkill(t, root, "good", "name: good\ndescription: Fine.\n", "G.")
	writeSkill(t, root, "bad", "name: [unclosed\ndescription: Broken.\n", "B.")

	report := Scan(Roots{UserSasmita: root})
	if _, ok := report.Skills["good"]; !ok {
		t.Fatal("good skill must load")
	}
	if _, ok := report.Skills["bad"]; ok {
		t.Fatal("broken skill must not load")
	}
	if len(report.LoadWarnings) == 0 {
		t.Fatal("broken skill should warn")
	}
}
