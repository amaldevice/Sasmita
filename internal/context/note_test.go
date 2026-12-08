package context_test

import (
	"testing"
	"time"

	ctxlayout "github.com/amaldevice/sasmita/internal/context"
)

// A context note is attached to a user turn and carries only what changed
// since the previous note (GLOSSARY, TAD §11.3). Day precision means an
// unchanged day is never repeated.
func TestContextNoteBuilderEmitsOnlyDeltas(t *testing.T) {
	builder := ctxlayout.NewNoteBuilder()
	day1 := time.Date(2026, 11, 26, 8, 0, 0, 0, time.UTC)
	in := ctxlayout.NoteInput{
		Workspace:   []string{"root=/work"},
		Attachments: []string{"file:///a.png"},
		Memory:      []string{"pref-dark"},
	}

	first := builder.Next(day1, in)
	const wantFirst = "date: 2026-11-26\nworkspace: root=/work\nattachment: file:///a.png\nmemory: pref-dark"
	if first != wantFirst {
		t.Fatalf("first note = %q, want %q", first, wantFirst)
	}
	if again := builder.Next(day1.Add(9*time.Hour), in); again != "" {
		t.Fatalf("unchanged note = %q, want empty", again)
	}

	day2 := day1.AddDate(0, 0, 1)
	changed := ctxlayout.NoteInput{
		Workspace:   []string{"root=/work"},
		Attachments: []string{"file:///a.png", "file:///b.png"},
		Memory:      []string{"pref-dark"},
	}
	const wantSecond = "date: 2026-11-27\nattachment: file:///b.png"
	if got := builder.Next(day2, changed); got != wantSecond {
		t.Fatalf("day-change note = %q, want %q", got, wantSecond)
	}

	changed.Workspace = []string{"root=/other"}
	if got := builder.Next(day2, changed); got != "workspace: root=/other" {
		t.Fatalf("workspace-change note = %q", got)
	}
}

// Project briefs ride the same delta path: first observation emits, repeats
// stay silent, and edits re-emit only the new line.
func TestContextNoteBuilderTracksProjectBrief(t *testing.T) {
	builder := ctxlayout.NewNoteBuilder()
	day := time.Date(2026, 12, 8, 8, 0, 0, 0, time.UTC)
	in := ctxlayout.NoteInput{Project: []string{"Kantor — Fokus Q3.", "reference docs (1): roadmap.md (indexed)"}}
	first := builder.Next(day, in)
	const want = "date: 2026-12-08\nproject: Kantor — Fokus Q3.\nproject: reference docs (1): roadmap.md (indexed)"
	if first != want {
		t.Fatalf("first note = %q, want %q", first, want)
	}
	if again := builder.Next(day, in); again != "" {
		t.Fatalf("unchanged note = %q, want empty", again)
	}
	edited := ctxlayout.NoteInput{Project: []string{"Kantor — Fokus Q4.", "reference docs (1): roadmap.md (indexed)"}}
	if got := builder.Next(day, edited); got != "project: Kantor — Fokus Q4." {
		t.Fatalf("edited note = %q", got)
	}
}

// ProjectDelta joins the note dateless: no date line, per-conversation state,
// silent on repeats.
func TestNoteRegistryProjectDeltaIsDateless(t *testing.T) {
	registry := ctxlayout.NewNoteRegistry()
	lines := []string{"Kantor — Fokus Q3.", "reference docs (1): roadmap.md (indexed)"}
	first := registry.ProjectDelta("c1", lines)
	const want = "project: Kantor — Fokus Q3.\nproject: reference docs (1): roadmap.md (indexed)"
	if first != want {
		t.Fatalf("first delta = %q, want %q", first, want)
	}
	if again := registry.ProjectDelta("c1", lines); again != "" {
		t.Fatalf("unchanged delta = %q, want empty", again)
	}
	if other := registry.ProjectDelta("c2", lines); other != want {
		t.Fatalf("other conversation delta = %q, want %q", other, want)
	}
}
