package repositories_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newTestProject(id, name string, now time.Time) *domain.Project {
	return &domain.Project{ID: id, Name: name, CreatedAt: now, UpdatedAt: now}
}

func openProjectDocsDB(t *testing.T) (*repositories.Store, time.Time) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "projects.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	store := repositories.New(db)
	if err := store.CreateProject(context.Background(), newTestProject("p1", "Work", now)); err != nil {
		t.Fatal(err)
	}
	return store, now
}

func seedProjectDoc(t *testing.T, store *repositories.Store, now time.Time) repositories.ProjectDocument {
	t.Helper()
	doc := repositories.ProjectDocument{
		ID: "doc-1", ProjectID: "p1", RelPath: "docs/roadmap.md", Format: "md",
		Title: "Roadmap", SizeBytes: 64, IndexedAt: now, CreatedAt: now, UpdatedAt: now,
		Status: repositories.ProjectDocIndexed,
	}
	if err := store.UpsertProjectDocument(context.Background(), doc); err != nil {
		t.Fatal(err)
	}
	chunks := []repositories.ProjectDocChunk{
		{PartIndex: 1, Anchor: "Intro", Heading: "Roadmap intro", Content: "sqlite fts5 external content index for project knowledge"},
		{PartIndex: 2, Anchor: "Goals", Heading: "Goals", Content: "launch checklist and release planning notes"},
	}
	if err := store.ReplaceProjectDocChunks(context.Background(), doc.ID, doc.ProjectID, chunks, now); err != nil {
		t.Fatal(err)
	}
	return doc
}

// The 026 migration exposes the FTS5 chunk index the research prescribes.
func TestProjectDocsMigrationExposesFTS(t *testing.T) {
	if migrations.Latest < 26 {
		t.Fatalf("Latest = %d, want at least 26", migrations.Latest)
	}
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "mig.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"project_documents", "project_doc_chunks", "project_doc_fts"} {
		var name string
		if err := db.QueryRow(
			`SELECT name FROM sqlite_master WHERE type = 'table' AND name = ?`, table,
		).Scan(&name); err != nil {
			t.Fatalf("table %s missing: %v", table, err)
		}
	}
	var sql string
	if err := db.QueryRow(
		`SELECT sql FROM sqlite_master WHERE name = 'project_doc_fts'`).Scan(&sql); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"remove_diacritics 2", "prefix='2 3'", "content='project_doc_chunks'"} {
		if !strings.Contains(sql, want) {
			t.Fatalf("project_doc_fts = %q, want %q", sql, want)
		}
	}
}

// BM25 ranks the heading match above the body match; isolation is per project.
func TestSearchProjectDocsRanksAndIsolates(t *testing.T) {
	store, now := openProjectDocsDB(t)
	seedProjectDoc(t, store, now)
	ctx := context.Background()
	if err := store.CreateProject(ctx, newTestProject("p2", "Second", now)); err != nil {
		t.Fatal(err)
	}
	other := repositories.ProjectDocument{
		ID: "doc-2", ProjectID: "p2", RelPath: "docs/other.md", Format: "md",
		Title: "Other", IndexedAt: now, CreatedAt: now, UpdatedAt: now,
		Status: repositories.ProjectDocIndexed,
	}
	if err := store.UpsertProjectDocument(ctx, other); err != nil {
		t.Fatal(err)
	}
	if err := store.ReplaceProjectDocChunks(ctx, other.ID, other.ProjectID, []repositories.ProjectDocChunk{
		{PartIndex: 1, Anchor: "Intro", Heading: "Roadmap intro", Content: "sqlite fts5 external content index for project knowledge"},
	}, now); err != nil {
		t.Fatal(err)
	}

	hits, err := store.SearchProjectDocs(ctx, "p1", "roadmap", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("no hits for a heading term")
	}
	// The heading carries the 2.5x BM25 weight: part 1 outranks part 2's body.
	if hits[0].PartIndex != 1 || hits[0].RelPath != "docs/roadmap.md" {
		t.Fatalf("top hit = %+v, want part 1 of docs/roadmap.md", hits[0])
	}
	if hits[0].Snippet == "" {
		t.Fatal("hit has no snippet")
	}
	for _, hit := range hits {
		if hit.RelPath == "docs/other.md" {
			t.Fatalf("cross-project leak: %+v", hit)
		}
	}
	if _, err := store.SearchProjectDocs(ctx, "", "roadmap", "", 5); err != nil {
		t.Fatal(err)
	}
	isolated, err := store.SearchProjectDocs(ctx, "p2", "checklist", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(isolated) != 0 {
		t.Fatalf("p2 search leaked p1 chunks: %+v", isolated)
	}
}

// path_prefix narrows to one folder; traversal is refused.
func TestSearchProjectDocsPathPrefix(t *testing.T) {
	store, now := openProjectDocsDB(t)
	seedProjectDoc(t, store, now)
	ctx := context.Background()
	hits, err := store.SearchProjectDocs(ctx, "p1", "checklist", "docs", 5)
	if err != nil || len(hits) != 1 {
		t.Fatalf("hits = %+v (err %v), want the docs/ chunk", hits, err)
	}
	empty, err := store.SearchProjectDocs(ctx, "p1", "checklist", "other", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(empty) != 0 {
		t.Fatalf("prefix mismatch returned %+v", empty)
	}
	if _, err := store.SearchProjectDocs(ctx, "p1", "checklist", "../docs", 5); err == nil {
		t.Fatal("traversal prefix was accepted")
	}
}

// Replacing chunks reindexes; deleting the document cleans the FTS index.
func TestProjectDocReplaceAndDeleteMaintainFTS(t *testing.T) {
	store, now := openProjectDocsDB(t)
	doc := seedProjectDoc(t, store, now)
	ctx := context.Background()
	if err := store.ReplaceProjectDocChunks(ctx, doc.ID, doc.ProjectID, []repositories.ProjectDocChunk{
		{PartIndex: 1, Anchor: "Intro", Heading: "Plans", Content: "entirely rewritten plans"},
	}, now); err != nil {
		t.Fatal(err)
	}
	stale, err := store.SearchProjectDocs(ctx, "p1", "checklist", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(stale) != 0 {
		t.Fatalf("replaced chunks still indexed: %+v", stale)
	}
	if err := store.DeleteProjectDocument(ctx, doc.ID); err != nil {
		t.Fatal(err)
	}
	gone, err := store.SearchProjectDocs(ctx, "p1", "rewritten", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(gone) != 0 {
		t.Fatalf("deleted document still indexed: %+v", gone)
	}
	listed, err := store.ListProjectDocuments(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(listed) != 0 {
		t.Fatalf("documents = %+v, want none after delete", listed)
	}
}
