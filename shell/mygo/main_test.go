package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// The shipped shell must enable automatic compaction: a zero budget makes
// ShouldCompact inert, however well-tested the compactor is in isolation.
func TestShippedConfigEnablesAutoCompaction(t *testing.T) {
	cfg := appConfig(openai.Adapter{ProviderID: "openai"}, "gpt-test", t.TempDir(), &artifacts.Service{})
	if cfg.InputBudgetTokens <= 0 {
		t.Fatalf("InputBudgetTokens = %d, want a real model input budget", cfg.InputBudgetTokens)
	}
	if cfg.CompactionThreshold <= 0 || cfg.CompactionThreshold > 1 {
		t.Fatalf("CompactionThreshold = %v, want a fraction of the input budget", cfg.CompactionThreshold)
	}
}

// A fresh install has no provider configured. The shell must still open so
// onboarding can add one; runs fail closed with a plain-language error.
func TestDefaultProviderWithoutBaseURLFailsClosed(t *testing.T) {
	p := defaultProvider("")
	if p.Name() != "unconfigured" {
		t.Fatalf("Name() = %q, want unconfigured", p.Name())
	}
	err := p.Stream(context.Background(), model.StreamRequest{}, func(model.StreamEvent) {})
	if !errors.Is(err, adapters.ErrNoProviderConfigured) {
		t.Fatalf("Stream error = %v, want ErrNoProviderConfigured", err)
	}
}

func TestSetupSucceedsWithoutProviderEnv(t *testing.T) {
	t.Setenv("SASMITA_HOME", t.TempDir())
	t.Setenv("SASMITA_DB_PATH", t.TempDir()+"/sasmita.db")
	t.Setenv("SASMITA_OPENAI_BASE_URL", "")
	var shell shellService
	if err := setup(&shell); err != nil {
		t.Fatalf("setup with no provider env: %v", err)
	}
	if shell.bindings == nil || shell.app == nil {
		t.Fatal("setup did not initialise bindings and application services")
	}
}

// The renderer calls these by name, so the shipped shell service itself must
// expose them: the desktop Service implementing the interface is not enough.
func TestShellBindsApprovalCommands(t *testing.T) {
	t.Setenv("SASMITA_HOME", t.TempDir())
	t.Setenv("SASMITA_DB_PATH", t.TempDir()+"/sasmita.db")
	t.Setenv("SASMITA_OPENAI_BASE_URL", "")
	var shell shellService
	if err := setup(&shell); err != nil {
		t.Fatalf("setup: %v", err)
	}
	pending, err := shell.ListPendingApprovals(context.Background(), "c1")
	if err != nil || len(pending) != 0 {
		t.Fatalf("ListPendingApprovals = %+v (err %v)", pending, err)
	}
	if _, err := shell.ResolveApproval(context.Background(), "missing", domain.ApprovalAllowOnce, "", nil); !errors.Is(err, domain.ErrApprovalNotFound) {
		t.Fatalf("ResolveApproval(missing) = %v, want ErrApprovalNotFound", err)
	}
}

func TestShellBindsArtifactCommands(t *testing.T) {
	t.Setenv("SASMITA_HOME", t.TempDir())
	t.Setenv("SASMITA_DB_PATH", t.TempDir()+"/sasmita.db")
	t.Setenv("SASMITA_OPENAI_BASE_URL", "")
	var shell shellService
	if err := setup(&shell); err != nil {
		t.Fatalf("setup: %v", err)
	}
	ctx := context.Background()
	created, err := shell.app.CreateArtifact(ctx, artifacts.CreateInput{
		Source:     "<html><head><title>End to End</title></head><body>ok</body></html>",
		SourceKind: artifacts.SourceHTML,
	})
	if err != nil {
		t.Fatalf("CreateArtifact: %v", err)
	}
	list, err := shell.ListArtifacts(ctx)
	if err != nil || len(list) != 1 || list[0].ID != created.ID || list[0].Title != "End to End" {
		t.Fatalf("ListArtifacts = %+v (err %v)", list, err)
	}
	opened, err := shell.OpenArtifact(ctx, created.ID)
	if err != nil || opened.Ref != created.Ref || len(opened.Versions) != 1 {
		t.Fatalf("OpenArtifact = %+v (err %v)", opened, err)
	}
}

// Startup protects existing data before applying pending migrations: the
// archive records schema version 0 while the live handle reaches Latest.
func TestSetupTakesAutomaticSnapshotBeforeMigrating(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SASMITA_HOME", t.TempDir())
	t.Setenv("SASMITA_DB_PATH", filepath.Join(dir, "sasmita.db"))
	t.Setenv("SASMITA_OPENAI_BASE_URL", "")
	var shell shellService
	if err := setup(&shell); err != nil {
		t.Fatalf("setup: %v", err)
	}
	snaps := shellAutomaticSnapshots(t, dir)
	if len(snaps) != 1 {
		t.Fatalf("automatic snapshots at startup = %d, want 1", len(snaps))
	}
	manifest := shellArchiveManifest(t, snaps[0])
	if manifest.Format != backup.Format || manifest.SchemaVersion != 0 {
		t.Fatalf("snapshot format/version = %q/%d, want %q/0", manifest.Format, manifest.SchemaVersion, backup.Format)
	}
	if shell.data == nil || shell.data.DB() == nil {
		t.Fatal("setup did not wire the backup service to the live database")
	}
	if version, err := migrations.Version(shell.data.DB()); err != nil {
		t.Fatal(err)
	} else if version != migrations.Latest {
		t.Fatalf("live schema version = %d, want %d", version, migrations.Latest)
	}
}

// If the automatic snapshot cannot be written, setup reports the failure and
// leaves the database unmigrated instead of upgrading without a safety copy.
func TestSetupStopsWhenAutomaticSnapshotFails(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sasmita.db")
	// Ensure() creates the backup directory, so make it unwritable instead of
	// replacing it with a file; the snapshot must then fail after setup starts.
	autoDir := filepath.Join(dir, backup.AutoDirName)
	if err := os.Mkdir(autoDir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(autoDir, 0o700) })
	t.Setenv("SASMITA_HOME", t.TempDir())
	t.Setenv("SASMITA_DB_PATH", dbPath)
	t.Setenv("SASMITA_OPENAI_BASE_URL", "")
	var shell shellService
	err := setup(&shell)
	if err == nil || !strings.Contains(err.Error(), "automatic backup") {
		t.Fatalf("setup error = %v, want a plain automatic-backup failure", err)
	}
	probe, openErr := sqlite.Open(dbPath)
	if openErr != nil {
		t.Fatal(openErr)
	}
	defer probe.Close()
	var tables int
	if err := probe.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='projects'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatal("setup applied a migration after the failed automatic backup")
	}
}

func shellAutomaticSnapshots(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, backup.AutoDirName))
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		name := entry.Name()
		if entry.Type().IsRegular() && strings.HasPrefix(name, backup.AutoPrefix) && strings.HasSuffix(name, backup.AutoSuffix) {
			found = append(found, filepath.Join(dir, backup.AutoDirName, name))
		}
	}
	return found
}

func shellArchiveManifest(t *testing.T, archive string) backup.Manifest {
	t.Helper()
	file, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			t.Fatal("archive has no manifest")
		}
		if err != nil {
			t.Fatal(err)
		}
		if header.Name != backup.ManifestName {
			continue
		}
		raw, err := io.ReadAll(tr)
		if err != nil {
			t.Fatal(err)
		}
		var manifest backup.Manifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		return manifest
	}
}
