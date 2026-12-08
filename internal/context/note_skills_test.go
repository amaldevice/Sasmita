package context_test

import (
	"strings"
	"testing"
	"time"

	ctxlayout "github.com/amaldevice/sasmita/internal/context"
)

// Skill lines ride the same delta path as the project brief: the catalog and
// newly activated <skill_content> blocks emit once, repeats stay silent, and
// an empty skill set keeps the note byte-identical to a skill-less one.
func TestContextNoteBuilderTracksSkills(t *testing.T) {
	builder := ctxlayout.NewNoteBuilder()
	day := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)

	empty := builder.Next(day, ctxlayout.NoteInput{})
	if empty != "date: 2026-12-08" {
		t.Fatalf("empty note = %q", empty)
	}

	in := ctxlayout.NoteInput{Skills: []string{
		"available_skills: helper — Helps.",
		"<skill_content name=\"helper\">\nDo things.\n</skill_content>",
	}}
	first := builder.Next(day, in)
	if !strings.Contains(first, "skills: available_skills: helper — Helps.") {
		t.Fatalf("catalog missing: %q", first)
	}
	if !strings.Contains(first, "skills: <skill_content name=\"helper\">") {
		t.Fatalf("content missing: %q", first)
	}
	if again := builder.Next(day, in); again != "" {
		t.Fatalf("unchanged note = %q, want empty", again)
	}
	// Activating a second skill emits only its block, not the catalog again.
	more := ctxlayout.NoteInput{Skills: []string{
		"available_skills: helper — Helps.",
		"<skill_content name=\"helper\">\nDo things.\n</skill_content>",
		"<skill_content name=\"review\">\nCheck.\n</skill_content>",
	}}
	got := builder.Next(day, more)
	if strings.Contains(got, "available_skills") {
		t.Fatalf("catalog re-emitted: %q", got)
	}
	if !strings.Contains(got, "skills: <skill_content name=\"review\">") {
		t.Fatalf("new content missing: %q", got)
	}
}

// ResetSkills re-emits the catalog and content on the next turn: compaction
// drops the carrying turns, so the delta state must forget them.
func TestNoteRegistryResetSkillsReemits(t *testing.T) {
	registry := ctxlayout.NewNoteRegistry()
	day := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	in := ctxlayout.NoteInput{Skills: []string{"available_skills: helper — Helps."}}
	if first := registry.Next("c1", day, in); !strings.Contains(first, "available_skills") {
		t.Fatalf("first = %q", first)
	}
	if again := registry.Next("c1", day, in); again != "" {
		t.Fatalf("repeat = %q, want empty", again)
	}
	registry.ResetSkills("c1")
	if got := registry.Next("c1", day, in); !strings.Contains(got, "skills: available_skills") {
		t.Fatalf("after reset = %q, want re-emit", got)
	}
	// Other conversations keep their own delta state.
	if got := registry.Next("c2", day, in); !strings.Contains(got, "available_skills") {
		t.Fatalf("c2 first = %q", got)
	}
}
