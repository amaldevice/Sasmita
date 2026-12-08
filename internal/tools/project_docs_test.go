package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

type stubProjectSearcher struct {
	hits                               []ProjectDocHit
	err                                error
	calls                              int
	lastProject, lastQuery, lastPrefix string
	lastLimit                          int
}

func (s *stubProjectSearcher) SearchProjectDocs(ctx context.Context, projectID, query, pathPrefix string, limit int) ([]ProjectDocHit, error) {
	s.calls++
	s.lastProject, s.lastQuery, s.lastPrefix, s.lastLimit = projectID, query, pathPrefix, limit
	if s.err != nil {
		return nil, s.err
	}
	return s.hits, nil
}

func projectDocsScope() context.Context {
	return WithScope(context.Background(), Scope{
		Roots: []string{"/work/proj"}, RunID: "r1", Mode: "chat", ProjectID: "p1",
	})
}

func executeProjectDocs(t *testing.T, tool projectDocsTool, ctx context.Context, args map[string]any) projectDocsOutput {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := tool.Execute(ctx, raw)
	if err != nil {
		t.Fatalf("Execute returned Go error: %v", err)
	}
	var out projectDocsOutput
	if err := json.Unmarshal([]byte(encoded), &out); err != nil {
		t.Fatalf("output is not structured JSON: %q (%v)", encoded, err)
	}
	return out
}

func sampleHit() ProjectDocHit {
	return ProjectDocHit{
		RelPath: "docs/roadmap.md", Format: "md", Title: "roadmap",
		PartIndex: 2, Anchor: "Goals", IndexedAt: time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC),
		Snippet: "…rencana kantor kuartal tiga…", Score: -1.25,
	}
}

// Ranked hits carry the project provenance and replay anchors.
func TestSearchProjectDocsReturnsRankedHits(t *testing.T) {
	stub := &stubProjectSearcher{hits: []ProjectDocHit{sampleHit()}}
	out := executeProjectDocs(t, projectDocsTool{search: stub}, projectDocsScope(),
		map[string]any{"query": "kantor", "limit": 5})
	if out.Provenance != UntrustedProjectDataProvenance {
		t.Fatalf("provenance = %q", out.Provenance)
	}
	if len(out.Results) != 1 {
		t.Fatalf("results = %+v", out.Results)
	}
	got := out.Results[0]
	if got.Path != "docs/roadmap.md" || got.Anchor != "Goals" || got.Part != 2 || got.Score != -1.25 {
		t.Fatalf("hit = %+v", got)
	}
	if stub.lastProject != "p1" || stub.lastQuery != "kantor" || stub.lastLimit != 5 {
		t.Fatalf("searcher got project=%q query=%q limit=%d", stub.lastProject, stub.lastQuery, stub.lastLimit)
	}
}

// Outside a project, or with no project folder in scope, the tool fails
// closed with structured scope JSON instead of a crash.
func TestSearchProjectDocsFailsClosedWithoutProject(t *testing.T) {
	stub := &stubProjectSearcher{hits: []ProjectDocHit{sampleHit()}}
	tool := projectDocsTool{search: stub}

	for name, ctx := range map[string]context.Context{
		"no scope":   context.Background(),
		"no project": WithScope(context.Background(), Scope{Roots: []string{"/work"}}),
		"no roots":   WithScope(context.Background(), Scope{ProjectID: "p1"}),
	} {
		out := executeProjectDocs(t, tool, ctx, map[string]any{"query": "kantor"})
		if out.Error == nil || out.Error.Kind != "scope" {
			t.Fatalf("%s: want scope error, got %+v", name, out)
		}
	}
	if stub.calls != 0 {
		t.Fatalf("searcher ran %d times without a project scope", stub.calls)
	}
}

// Query and prefix validation rejects control before any index access.
func TestSearchProjectDocsValidatesInput(t *testing.T) {
	stub := &stubProjectSearcher{}
	tool := projectDocsTool{search: stub}
	ctx := projectDocsScope()
	for name, args := range map[string]map[string]any{
		"empty query": {"query": "  "},
		"path query":  {"query": "/etc/passwd"},
		"traversal":   {"query": "ok", "path_prefix": "../docs"},
		"absolute":    {"query": "ok", "path_prefix": "/docs"},
	} {
		raw, _ := json.Marshal(args)
		if _, err := tool.Execute(ctx, raw); err == nil {
			t.Fatalf("%s: accepted", name)
		}
	}
	if stub.calls != 0 {
		t.Fatalf("searcher ran %d times on invalid input", stub.calls)
	}
	// Limits clamp to the 1..10 window with a default of 5.
	executeProjectDocs(t, tool, ctx, map[string]any{"query": "ok", "limit": 99})
	if stub.lastLimit != 10 {
		t.Fatalf("limit = %d, want 10", stub.lastLimit)
	}
	executeProjectDocs(t, tool, ctx, map[string]any{"query": "ok"})
	if stub.lastLimit != 5 {
		t.Fatalf("default limit = %d, want 5", stub.lastLimit)
	}
}

// Oversized output shrinks snippets instead of dropping hits.
func TestSearchProjectDocsTrimsToOutputCap(t *testing.T) {
	hits := make([]ProjectDocHit, 0, 10)
	for i := 0; i < 10; i++ {
		hit := sampleHit()
		hit.Snippet = strings.Repeat("rencana kantor kuartal tiga target angka data ", 30)
		hits = append(hits, hit)
	}
	out := executeProjectDocs(t, projectDocsTool{search: &stubProjectSearcher{hits: hits}},
		projectDocsScope(), map[string]any{"query": "kantor", "limit": 10})
	if !out.Truncated || len(out.Results) != 10 {
		t.Fatalf("truncated=%v results=%d", out.Truncated, len(out.Results))
	}
	encoded, _ := json.Marshal(out)
	if len(encoded) > projectDocsOutputCap {
		t.Fatalf("output = %d bytes, want within %d", len(encoded), projectDocsOutputCap)
	}
}

// Registration is opt-in: nil keeps the tool out of the frozen definitions.
func TestSearchProjectDocsRegistersOnlyWithIndex(t *testing.T) {
	with := New(Config{ProjectDocs: &stubProjectSearcher{}})
	if _, ok := with.Spec("search_project_docs"); !ok {
		t.Fatal("tool missing with an index configured")
	}
	names := map[string]bool{}
	for _, def := range with.Definitions() {
		names[def.Name] = true
	}
	if !names["search_project_docs"] {
		t.Fatal("tool missing from frozen definitions")
	}
	without := New(Config{})
	if _, ok := without.Spec("search_project_docs"); ok {
		t.Fatal("tool registered without an index")
	}
}
