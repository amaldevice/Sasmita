package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustParse(t *testing.T, dir, doc string) (Skill, []string) {
	t.Helper()
	skill, warnings, err := Parse(dir, []byte(doc))
	if err != nil {
		t.Fatalf("Parse() error = %v", err)
	}
	return skill, warnings
}

func TestParseFullFrontmatter(t *testing.T) {
	skill, warnings := mustParse(t, "review", `---
name: review
description: Review a pull request for correctness.
license: MIT
compatibility: Needs git in PATH.
allowed-tools: Read Bash(git:*)
tags: [code, review]
version: "1.2"
author: Sasmita Team
metadata:
  internal: "false"
  area: backend
---

# Review

Checklist here.
`)
	if len(warnings) != 0 {
		t.Fatalf("warnings = %v, want none", warnings)
	}
	if skill.Name != "review" || skill.Dir != "review" {
		t.Fatalf("name/dir = %q/%q", skill.Name, skill.Dir)
	}
	if skill.Description != "Review a pull request for correctness." {
		t.Fatalf("description = %q", skill.Description)
	}
	if skill.License != "MIT" || skill.Compatibility != "Needs git in PATH." {
		t.Fatalf("license/compat = %q/%q", skill.License, skill.Compatibility)
	}
	if got := skill.AllowedTools; len(got) != 2 || got[0] != "Read" || got[1] != "Bash(git:*)" {
		t.Fatalf("allowed-tools = %v", got)
	}
	if len(skill.Tags) != 2 || skill.Tags[0] != "code" {
		t.Fatalf("tags = %v", skill.Tags)
	}
	if skill.Version != "1.2" || skill.Author != "Sasmita Team" {
		t.Fatalf("version/author = %q/%q", skill.Version, skill.Author)
	}
	if skill.Metadata["area"] != "backend" || skill.Metadata["version"] != "1.2" {
		t.Fatalf("metadata = %v", skill.Metadata)
	}
	if skill.DisableModelInvocation || skill.Internal {
		t.Fatal("flags should be false")
	}
	if skill.Body != "# Review\n\nChecklist here." {
		t.Fatalf("body = %q", skill.Body)
	}
}

func TestParseSequenceAllowedToolsAndFlags(t *testing.T) {
	skill, _ := mustParse(t, "scan", `---
name: scan
description: Scan things.
allowed-tools:
  - Read
  - Bash
disable-model-invocation: "true"
metadata:
  internal: true
---
Body.
`)
	if len(skill.AllowedTools) != 2 || skill.AllowedTools[1] != "Bash" {
		t.Fatalf("allowed-tools = %v", skill.AllowedTools)
	}
	if !skill.DisableModelInvocation {
		t.Fatal("disable-model-invocation should parse from string")
	}
	if !skill.Internal {
		t.Fatal("metadata.internal should mark skill internal")
	}
}

func TestSplitRejectsNonYAMLMarker(t *testing.T) {
	for _, doc := range []string{"---js\nname: x\n---\nbody", "---toml\nname: x\n---\nbody", "no frontmatter\n---\nbody"} {
		if _, _, err := SplitFrontmatter([]byte(doc)); err == nil {
			t.Fatalf("SplitFrontmatter(%q) should fail", doc)
		}
	}
}

func TestSplitKeepsBodyDashes(t *testing.T) {
	_, body, err := SplitFrontmatter([]byte("---\nname: x\ndescription: y\n---\n# T\n\n---\n\nMore.\n"))
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "# T\n\n---\n\nMore.\n" {
		t.Fatalf("body = %q", body)
	}
}

func TestParseRequiresNameAndDescription(t *testing.T) {
	for _, doc := range []string{
		"---\ndescription: Only a description.\n---\nBody.",
		"---\nname: noname\n---\nBody.",
		"---\nname: '  '\ndescription: Blank name.\n---\nBody.",
	} {
		if _, _, err := Parse("d", []byte(doc)); err == nil {
			t.Fatalf("Parse(%q) should fail", doc)
		}
	}
}

func TestParseLenientWarnings(t *testing.T) {
	_, warnings := mustParse(t, "folder", "---\nname: Other!\ndescription: Fine.\n---\nBody.")
	joined := strings.Join(warnings, "; ")
	if !strings.Contains(joined, "folder") || (!strings.Contains(joined, "only letters") && !strings.Contains(joined, "lowercase")) {
		t.Fatalf("warnings = %v", warnings)
	}
	long := strings.Repeat("a", 70)
	_, warnings = mustParse(t, long, "---\nname: "+long+"\ndescription: Fine.\n---\nBody.")
	if strings.Join(warnings, ";") == "" || !strings.Contains(strings.Join(warnings, ";"), "exceeds 64") {
		t.Fatalf("long name should warn, got %v", warnings)
	}
}

func TestParseSanitizesControlChars(t *testing.T) {
	skill, _ := mustParse(t, "clean", "---\nname: clean\x00name\ndescription: Has\x07 bell and  spaces.\n---\nBody.")
	if skill.Name != "cleanname" {
		t.Fatalf("name = %q", skill.Name)
	}
	if skill.Description != "Has bell and spaces." {
		t.Fatalf("description = %q", skill.Description)
	}
}

func TestParseUnquotedColonDescription(t *testing.T) {
	skill, _ := mustParse(t, "when", "---\nname: when\ndescription: Use when: the time comes.\n---\nBody.")
	if skill.Description != "Use when: the time comes." {
		t.Fatalf("description = %q", skill.Description)
	}
}

func TestParseTruncatesLongDescription(t *testing.T) {
	skill, warnings := mustParse(t, "big", "---\nname: big\ndescription: "+strings.Repeat("x", 1100)+"\n---\nBody.")
	if len([]rune(skill.Description)) != MaxDescriptionRunes {
		t.Fatalf("description runes = %d", len([]rune(skill.Description)))
	}
	if !strings.Contains(strings.Join(warnings, ";"), "truncated") {
		t.Fatalf("warnings = %v", warnings)
	}
}

func TestParseBOMAndCRLF(t *testing.T) {
	skill, _ := mustParse(t, "bom", "\xEF\xBB\xBF---\r\nname: bom\r\ndescription: With BOM.\r\n---\r\nBody.\r\n")
	if skill.Name != "bom" || skill.Body != "Body." {
		t.Fatalf("skill = %+v", skill)
	}
}

func TestParseSizeBounds(t *testing.T) {
	big := "---\nname: big\ndescription: " + strings.Repeat("y", MaxFrontmatterBytes) + "\n---\nBody."
	if _, _, err := Parse("big", []byte(big)); err == nil {
		t.Fatal("oversized frontmatter should fail")
	}
	if _, _, err := Parse("big", make([]byte, MaxSkillFileBytes+1)); err == nil {
		t.Fatal("oversized file should fail")
	}
}

func TestReadSkillFileRoundTrip(t *testing.T) {
	dir := t.TempDir()
	skillDir := filepath.Join(dir, "helper")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte("---\nname: helper\ndescription: Helps out.\n---\nDo things.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	skill, _, err := ReadSkillFile(skillDir)
	if err != nil {
		t.Fatal(err)
	}
	if skill.Name != "helper" || skill.Dir != "helper" || skill.Body != "Do things." {
		t.Fatalf("skill = %+v", skill)
	}
}
