package tools

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/skills"
)

type stubSkillLookup struct {
	entries map[string]skills.Entry
}

func (s *stubSkillLookup) GetSkill(_ context.Context, _, name string) (skills.Entry, error) {
	if e, ok := s.entries[name]; ok {
		return e, nil
	}
	return skills.Entry{}, errors.New("not found")
}

func skillTestDir(t *testing.T, resources map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for rel, content := range resources {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func executeSkillTool(t *testing.T, tool Tool, ctx context.Context, args map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	out, err := tool.Execute(ctx, raw)
	if err != nil {
		t.Fatalf("Execute: %v", err)
	}
	return out
}

// Activation returns the Tier 2 block plus the Tier 3 resource list, and the
// schema stays static so prompt-cache bytes never shift with disk contents.
func TestActivateSkillReturnsContentBlock(t *testing.T) {
	dir := skillTestDir(t, map[string]string{
		"SKILL.md":            "x",
		"references/guide.md": "guide",
		"scripts/run.sh":      "run",
	})
	lookup := &stubSkillLookup{entries: map[string]skills.Entry{
		"helper": {Skill: skills.Skill{Name: "helper", Description: "Helps.", Body: "Do things."}, Dir: dir},
	}}
	tool := activateSkillTool{lookup: lookup}
	out := executeSkillTool(t, tool, context.Background(), map[string]any{"name": "helper"})
	if !strings.Contains(out, `<skill_content name="helper">`) || !strings.Contains(out, "Do things.") {
		t.Fatalf("content block missing: %q", out)
	}
	if !strings.Contains(out, "skill_resources: ") || !strings.Contains(out, "references/guide.md") {
		t.Fatalf("resource list missing: %q", out)
	}
	if schema := string(tool.Spec().InputSchema); strings.Contains(schema, "enum") {
		t.Fatalf("activation schema must stay static, got %s", schema)
	}
}

// Unknown names fail closed without leaking which names exist.
func TestActivateSkillUnknownFails(t *testing.T) {
	tool := activateSkillTool{lookup: &stubSkillLookup{}}
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{"name":"ghost"}`)); err == nil {
		t.Fatal("unknown skill accepted")
	}
	if _, err := tool.Execute(context.Background(), json.RawMessage(`{"name":"  "}`)); err == nil {
		t.Fatal("empty name accepted")
	}
}

// Tier 3 reads stay inside references/, scripts/ and assets/ with symlink
// containment; everything else fails closed.
func TestReadSkillResourceBounds(t *testing.T) {
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := skillTestDir(t, map[string]string{
		"references/guide.md": "guide body",
		"SKILL.md":            "x",
	})
	// Symlink pointing outside the skill directory.
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(dir, "references", "link.md")); err != nil {
		t.Fatal(err)
	}
	lookup := &stubSkillLookup{entries: map[string]skills.Entry{
		"helper": {Skill: skills.Skill{Name: "helper", Body: "B."}, Dir: dir},
	}}
	tool := readSkillResourceTool{lookup: lookup}
	got := executeSkillTool(t, tool, context.Background(), map[string]any{"skill": "helper", "path": "references/guide.md"})
	if got != "guide body" {
		t.Fatalf("content = %q", got)
	}
	for name, args := range map[string]map[string]any{
		"absolute":       {"skill": "helper", "path": "/etc/passwd"},
		"traversal":      {"skill": "helper", "path": "references/../SKILL.md"},
		"outside tier":   {"skill": "helper", "path": "notes.txt"},
		"skill file":     {"skill": "helper", "path": "SKILL.md"},
		"hidden":         {"skill": "helper", "path": "references/.dot/hide.md"},
		"symlink escape": {"skill": "helper", "path": "references/link.md"},
		"unknown skill":  {"skill": "ghost", "path": "references/guide.md"},
		"empty":          {"skill": "helper", "path": "  "},
	} {
		raw, _ := json.Marshal(args)
		if _, err := tool.Execute(context.Background(), raw); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
}

// Registration is opt-in: nil keeps both tools out of the frozen definitions.
func TestSkillToolsRegisterOnlyWithLookup(t *testing.T) {
	with := New(Config{Skills: &stubSkillLookup{}})
	for _, name := range []string{"activate_skill", "read_skill_resource"} {
		if _, ok := with.Spec(name); !ok {
			t.Fatalf("tool %s missing with a lookup configured", name)
		}
	}
	names := map[string]bool{}
	for _, def := range with.Definitions() {
		names[def.Name] = true
	}
	if !names["activate_skill"] || !names["read_skill_resource"] {
		t.Fatal("skill tools missing from frozen definitions")
	}
	without := New(Config{})
	for _, name := range []string{"activate_skill", "read_skill_resource"} {
		if _, ok := without.Spec(name); ok {
			t.Fatalf("tool %s registered without a lookup", name)
		}
	}
}

// Project isolation flows through the run scope: the lookup sees the
// conversation's project ID.
func TestActivateSkillPassesProjectScope(t *testing.T) {
	lookup := &projectCapturingLookup{}
	tool := activateSkillTool{lookup: lookup}
	ctx := WithScope(context.Background(), Scope{ProjectID: "p1", Roots: []string{"/work"}})
	executeSkillTool(t, tool, ctx, map[string]any{"name": "helper"})
	if lookup.lastProject != "p1" {
		t.Fatalf("project = %q, want p1", lookup.lastProject)
	}
}

type projectCapturingLookup struct {
	lastProject string
}

func (l *projectCapturingLookup) GetSkill(_ context.Context, projectID, name string) (skills.Entry, error) {
	l.lastProject = projectID
	return skills.Entry{Skill: skills.Skill{Name: name, Body: "B."}, Dir: ""}, nil
}
