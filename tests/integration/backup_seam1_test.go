package integration_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// testMigrator stands in for a later build's migration lane: the snapshot is
// taken at Latest, then this extra migration lands before the restore.
type testMigrator func(*sql.DB) error

func (f testMigrator) Migrate(db *sql.DB) error { return f(db) }

// TestBackupSnapshotSurvivesLaterMigration is the user-observable backup loop:
// take one archive, advance the schema, restore, and find canonical history,
// an approval, an artifact and an imported image exactly as they were.
func TestBackupSnapshotSurvivesLaterMigration(t *testing.T) {
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	db, err := sqlite.Open(paths.DB)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	seedBackupData(t, db, paths)

	svc := backup.NewService(paths)
	archive := filepath.Join(dir, "backup.tar.gz")
	manifest, err := svc.Snapshot(db, archive)
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	if manifest.Format != backup.Format || manifest.SchemaVersion != migrations.Latest {
		t.Fatalf("manifest format/version = %q/%d", manifest.Format, manifest.SchemaVersion)
	}
	if got := manifest.Counts; got.Conversations != 1 || got.Approvals != 1 || got.Artifacts != 1 || got.Media != 1 {
		t.Fatalf("manifest counts = %+v", got)
	}
	if manifest.AppVersion == "" {
		t.Fatal("manifest has no app version")
	}

	// A later migration lands after the snapshot. The old archive must be
	// migrated forward before it becomes the live data directory.
	later := testMigrator(func(db *sql.DB) error {
		if _, err := db.Exec(`ALTER TABLE conversations ADD COLUMN future_note TEXT NOT NULL DEFAULT ''`); err != nil {
			return err
		}
		_, err := db.Exec(`INSERT OR REPLACE INTO schema_migrations(version) VALUES(?)`, migrations.Latest+1)
		return err
	})
	if err := later.Migrate(db); err != nil {
		t.Fatalf("later migration: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	svc.SetMigrator(later)
	restored, err := svc.Restore(archive)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restored.SchemaVersion != migrations.Latest+1 {
		t.Fatalf("restored schema version = %d, want %d", restored.SchemaVersion, migrations.Latest+1)
	}
	restoredDB := svc.DB()
	if restoredDB == nil {
		t.Fatal("restore did not reopen the live database")
	}
	defer restoredDB.Close()

	var title, note string
	if err := restoredDB.QueryRow(`SELECT title, future_note FROM conversations WHERE id = 'c1'`).Scan(&title, &note); err != nil {
		t.Fatalf("read restored conversation: %v", err)
	}
	if title != "Before backup" {
		t.Fatalf("restored title = %q", title)
	}
	var status string
	if err := restoredDB.QueryRow(`SELECT status FROM approvals WHERE id = 'a1'`).Scan(&status); err != nil {
		t.Fatalf("read restored approval: %v", err)
	}
	if status != domain.ApprovalPending {
		t.Fatalf("restored approval status = %q", status)
	}
	store := repositories.New(restoredDB)
	item, err := store.GetMediaItem(context.Background(), "abcdef")
	if err != nil {
		t.Fatalf("read restored media item: %v", err)
	}
	if item.Name != "pic.png" {
		t.Fatalf("restored media name = %q", item.Name)
	}
	var artifactURI string
	if err := restoredDB.QueryRow(`SELECT uri FROM artifacts WHERE id = 'abc123'`).Scan(&artifactURI); err != nil {
		t.Fatalf("read restored artifact: %v", err)
	}
	if artifactURI != "artifact://abc123" {
		t.Fatalf("restored artifact uri = %q", artifactURI)
	}

	artifactBytes, err := os.ReadFile(filepath.Join(paths.Artifacts, "abc123", "meta.json"))
	if err != nil {
		t.Fatalf("read restored artifact bytes: %v", err)
	}
	if string(artifactBytes) != `{"id":"abc123"}` {
		t.Fatalf("restored artifact bytes = %q", artifactBytes)
	}
	mediaBytes, err := os.ReadFile(filepath.Join(paths.Media, "ab", "abcdef"))
	if err != nil {
		t.Fatalf("read restored media bytes: %v", err)
	}
	if string(mediaBytes) != "image-bytes" {
		t.Fatalf("restored media bytes = %q", mediaBytes)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".sasmita-") {
			t.Fatalf("staging directory %q was left behind", entry.Name())
		}
	}
}

func seedBackupData(t *testing.T, db *sql.DB, paths backup.Paths) {
	t.Helper()
	ctx := context.Background()
	store := repositories.New(db)
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.UTC)
	stamp := "2026-11-29T10:00:00Z"

	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{
		ID: "c1", ProjectID: "p1", Title: "Before backup", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO runs(id, conversation_id, status, model_ref, harness_id, started_at, provider_id, attachments_json)
		VALUES('r1','c1','completed','gpt-test','chat',?,'','[]')`, stamp); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "a1", RunID: "r1", ConversationID: "c1", CallID: "call-1", ToolID: "read_file",
		Mode: "chat", ProjectID: "p1", Status: domain.ApprovalPending,
		Arguments: json.RawMessage(`{}`), ArgsHash: "args-hash", PolicyHash: "policy-hash",
		Action: "Read a file", Resource: "note.txt", Impact: "Read only", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateMediaItem(ctx, &domain.MediaItem{
		ID: "abcdef", Hash: "abcdef", Kind: "image", MIME: "image/png", Size: 11,
		Width: 2, Height: 2, Name: "pic.png", ConversationID: "c1", CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(paths.Artifacts, "abc123"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Artifacts, "abc123", "meta.json"), []byte(`{"id":"abc123"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO artifacts(id, project_id, uri, runtime_version, source_kind, created_at, updated_at)
		VALUES('abc123','p1','artifact://abc123','artifact-runtime/1','html',?,?)`, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(paths.Media, "ab"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(paths.Media, "ab", "abcdef"), []byte("image-bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
}
