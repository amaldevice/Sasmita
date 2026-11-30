package context_test

import (
	"math/rand"
	"strconv"
	"testing"
	"time"

	ctxlayout "github.com/amaldevice/sasmita/internal/context"
)

// Interleaved runs must not share the previous-snapshot/seen state that drives
// context-note deltas (GLOSSARY "context note"). A conversation switching away
// and back still sees only its own changes.
func TestNoteRegistryIsolatesInterleavedConversations(t *testing.T) {
	reg := ctxlayout.NewNoteRegistry()
	day := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	a := ctxlayout.NoteInput{
		Workspace:   []string{"root=/a"},
		Attachments: []string{"file:///a.png"},
		Memory:      []string{"pref-dark"},
	}
	b := ctxlayout.NoteInput{
		Workspace:   []string{"root=/b"},
		Attachments: []string{"file:///b.png"},
		Memory:      []string{"pref-light"},
	}

	const wantAFirst = "date: 2026-11-30\nworkspace: root=/a\nattachment: file:///a.png\nmemory: pref-dark"
	if got := reg.Next("conv-a", day, a); got != wantAFirst {
		t.Fatalf("first conv-a note = %q, want %q", got, wantAFirst)
	}
	const wantBFirst = "date: 2026-11-30\nworkspace: root=/b\nattachment: file:///b.png\nmemory: pref-light"
	if got := reg.Next("conv-b", day, b); got != wantBFirst {
		t.Fatalf("first conv-b note = %q, want %q", got, wantBFirst)
	}
	if got := reg.Next("conv-a", day.Add(time.Hour), a); got != "" {
		t.Fatalf("unchanged conv-a note = %q, want empty", got)
	}
	if got := reg.Next("conv-b", day.Add(time.Hour), b); got != "" {
		t.Fatalf("unchanged conv-b note = %q, want empty", got)
	}

	a.Attachments = append(append([]string(nil), a.Attachments...), "file:///a2.png")
	if got, want := reg.Next("conv-a", day, a), "attachment: file:///a2.png"; got != want {
		t.Fatalf("conv-a delta = %q, want %q", got, want)
	}
	b.Workspace = []string{"root=/b2"}
	if got, want := reg.Next("conv-b", day, b), "workspace: root=/b2"; got != want {
		t.Fatalf("conv-b delta = %q, want %q", got, want)
	}
}

// The legacy string path has its own seen set; one conversation observing a
// note must not suppress the same note in another conversation.
func TestNoteRegistryScopesLegacyObservations(t *testing.T) {
	reg := ctxlayout.NewNoteRegistry()
	day := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	if got := reg.Observe("conv-a", day, "mode:coding"); got != "mode:coding" {
		t.Fatalf("conv-a legacy note = %q", got)
	}
	if got := reg.Observe("conv-b", day, "mode:coding"); got != "mode:coding" {
		t.Fatalf("conv-b legacy note was suppressed by conv-a: %q", got)
	}
	if got := reg.Observe("conv-a", day, "mode:coding"); got != "" {
		t.Fatalf("conv-a legacy note repeated: %q", got)
	}
	if got := reg.Observe("conv-b", day, "mode:chat"); got != "mode:chat" {
		t.Fatalf("conv-b new legacy note = %q", got)
	}
}

// Property-style check: under any interleaving, the registry's output for a
// conversation equals what a dedicated single-conversation builder emits for
// the same sequence of inputs.
func TestNoteRegistryMatchesIndependentBuildersUnderInterleaving(t *testing.T) {
	rng := rand.New(rand.NewSource(127))
	reg := ctxlayout.NewNoteRegistry()
	ids := []string{"conv-a", "conv-b", "conv-c"}
	oracles := make(map[string]*ctxlayout.NoteBuilder, len(ids))
	inputs := make(map[string]ctxlayout.NoteInput, len(ids))
	for _, id := range ids {
		oracles[id] = ctxlayout.NewNoteBuilder()
		inputs[id] = ctxlayout.NoteInput{
			Workspace:   []string{"root=/" + id},
			Attachments: []string{"file:///" + id},
			Memory:      []string{"pref-" + id},
		}
	}
	day := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	for step := 0; step < 90; step++ {
		id := ids[rng.Intn(len(ids))]
		in := inputs[id]
		tag := id + "-" + strconv.Itoa(step)
		switch rng.Intn(5) {
		case 0:
			in.Workspace = append(append([]string(nil), in.Workspace...), "root=/"+tag)
		case 1:
			in.Attachments = append(append([]string(nil), in.Attachments...), "file:///"+tag)
		case 2:
			in.Memory = append(append([]string(nil), in.Memory...), "pref-"+tag)
		case 3:
			day = day.AddDate(0, 0, 1)
		}
		inputs[id] = in
		want := oracles[id].Next(day, in)
		if got := reg.Next(id, day, in); got != want {
			t.Fatalf("step %d conv %s: note = %q, want %q", step, id, got, want)
		}
	}
}
