package desktop_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// GetBugReport carries versions and aggregates but never secrets, local paths
// or message content — even when the history holds them.
func TestGetBugReportRedactsPayload(t *testing.T) {
	bindings, store := usageBindingService(t)
	ctx := t.Context()
	now := time.Now()
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c2", ProjectID: "p1", Title: "Secret chat", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(ctx, &domain.Message{
		ID: "u-secret", ConversationID: "c2", Role: domain.RoleUser,
		Content:   domain.TextContent("my apiKey sk-live-123 and baseUrl https://private.example.com"),
		CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}

	report, err := bindings.GetBugReport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.SchemaVersion != migrations.Latest {
		t.Fatalf("SchemaVersion = %d, want %d", report.SchemaVersion, migrations.Latest)
	}
	if report.OS == "" || report.Arch == "" {
		t.Fatalf("OS/Arch must be set: %+v", report)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	payload := string(raw)
	for _, forbidden := range []string{
		"sk-live-123", "private.example.com", "apiKey", "apikey", "api_key",
		"baseUrl", "base_url", "Authorization", "/Users/",
	} {
		if strings.Contains(strings.ToLower(payload), strings.ToLower(forbidden)) {
			t.Fatalf("bug report payload leaks %q: %s", forbidden, payload)
		}
	}
}

// Counts in the payload reflect the stored rows.
func TestGetBugReportCounts(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "bugreport.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Usage", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	bindings := desktop.NewService(appsvc.New(store, appsvc.Config{}))
	backupSvc := backup.NewService(backup.Paths{
		DB: dbPath, Artifacts: dir, Media: dir, AutomaticBackups: dir,
	})
	if _, err := backupSvc.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { backupSvc.Close() })
	bindings.SetBackup(backupSvc)

	report, err := bindings.GetBugReport(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if report.Counts.Conversations < 1 {
		t.Fatalf("Counts = %+v, want at least the seeded conversation", report.Counts)
	}
}
