package backup_test

import (
	"archive/tar"
	"compress/gzip"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

type recordingMigrator func(*sql.DB) error

func (f recordingMigrator) Migrate(db *sql.DB) error { return f(db) }

// The snapshot must describe the database before the first migration touches
// it. The injected migrator looks at the archive at the moment it is called.
func TestOpenWithAutoSnapshotRunsBeforeFirstMigration(t *testing.T) {
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	svc := backup.NewService(paths)
	var migrationsRun int
	svc.Migrator = recordingMigrator(func(db *sql.DB) error {
		migrationsRun++
		snaps := automaticSnapshots(t, dir)
		if len(snaps) != 1 {
			t.Fatalf("automatic snapshots at migration time = %d, want 1", len(snaps))
		}
		manifest := readArchiveManifest(t, snaps[0])
		if manifest.Format != backup.Format {
			t.Fatalf("snapshot format = %q, want %q", manifest.Format, backup.Format)
		}
		if manifest.SchemaVersion != 0 {
			t.Fatalf("snapshot schema version = %d, want 0 (snapshot must precede migration)", manifest.SchemaVersion)
		}
		return migrations.Migrate(db)
	})

	db, err := svc.OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if migrationsRun != 1 {
		t.Fatalf("migrator calls = %d, want 1", migrationsRun)
	}
	if version, err := migrations.Version(db); err != nil {
		t.Fatal(err)
	} else if version != migrations.Latest {
		t.Fatalf("live schema version = %d, want %d", version, migrations.Latest)
	}
	if got := len(automaticSnapshots(t, dir)); got != 1 {
		t.Fatalf("automatic snapshots = %d, want 1", got)
	}

	// A second startup with nothing pending must not write another archive.
	db2, err := backup.NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if got := len(automaticSnapshots(t, dir)); got != 1 {
		t.Fatalf("automatic snapshots after a second startup = %d, want 1", got)
	}
}

// A resolved layout can name the automatic backup directory explicitly; the
// legacy sibling-of-DB location must stay unused in that case.
func TestOpenWithAutoSnapshotUsesExplicitBackupDir(t *testing.T) {
	dir := t.TempDir()
	auto := filepath.Join(dir, "resolved-backups")
	paths := backup.Paths{
		DB:               filepath.Join(dir, "sasmita.db"),
		Artifacts:        filepath.Join(dir, "artifacts"),
		Media:            filepath.Join(dir, "media"),
		AutomaticBackups: auto,
	}
	db, err := backup.NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	entries, err := os.ReadDir(auto)
	if err != nil {
		t.Fatal(err)
	}
	var found int
	for _, entry := range entries {
		if entry.Type().IsRegular() && strings.HasPrefix(entry.Name(), backup.AutoPrefix) && strings.HasSuffix(entry.Name(), backup.AutoSuffix) {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("snapshots in resolved directory = %d, want 1", found)
	}
	if _, err := os.Stat(filepath.Join(dir, backup.AutoDirName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy automatic-backups directory was created: %v", err)
	}
}

// A failed automatic backup fails closed: no migration runs and the caller
// gets a plain error rather than an unprotected upgrade.
func TestFailedAutoSnapshotStopsMigration(t *testing.T) {
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	// A file where the automatic snapshot directory belongs makes writing it
	// fail without depending on permissions or platform quirks.
	writeFile(t, filepath.Join(dir, backup.AutoDirName), []byte("not a directory"))
	svc := backup.NewService(paths)
	called := false
	svc.Migrator = recordingMigrator(func(*sql.DB) error {
		called = true
		return nil
	})

	db, err := svc.OpenWithAutoSnapshot()
	if err == nil {
		t.Fatal("a failed automatic backup must fail startup")
	}
	if db != nil {
		t.Fatal("failed startup returned a live database handle")
	}
	if called {
		t.Fatal("migrator ran even though the automatic backup failed")
	}
	if !strings.Contains(err.Error(), "automatic backup") {
		t.Fatalf("error = %q, want a plain automatic-backup message", err)
	}

	probe, err := sqlite.Open(paths.DB)
	if err != nil {
		t.Fatal(err)
	}
	defer probe.Close()
	var tables int
	if err := probe.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='projects'`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Fatal("a migration ran after the failed automatic backup")
	}
}

func TestAutoSnapshotPrunesOnlyAutomaticBackups(t *testing.T) {
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	autoDir := filepath.Join(dir, backup.AutoDirName)
	oldNames := []string{
		backup.AutoPrefix + "20200101T000000000000000" + backup.AutoSuffix,
		backup.AutoPrefix + "20200102T000000000000000" + backup.AutoSuffix,
		backup.AutoPrefix + "20200103T000000000000000" + backup.AutoSuffix,
		backup.AutoPrefix + "20200104T000000000000000" + backup.AutoSuffix,
	}
	for _, name := range oldNames {
		writeFile(t, filepath.Join(autoDir, name), []byte("old"))
	}
	// User-made backups are never pruned, including one in the same folder.
	userInAutoDir := filepath.Join(autoDir, "my-backup.tar.gz")
	userInDataDir := filepath.Join(dir, "my-other-backup.tar.gz")
	writeFile(t, userInAutoDir, []byte("user"))
	writeFile(t, userInDataDir, []byte("user"))

	svc := backup.NewService(paths)
	svc.Migrator = recordingMigrator(func(db *sql.DB) error { return migrations.Migrate(db) })
	db, err := svc.OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if got := len(automaticSnapshots(t, dir)); got != backup.AutoKeep {
		t.Fatalf("automatic snapshots after pruning = %d, want %d", got, backup.AutoKeep)
	}
	// The oldest automatic archives are gone; the newest one is valid.
	for _, name := range oldNames[:len(oldNames)-backup.AutoKeep+1] {
		if _, err := os.Stat(filepath.Join(autoDir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("old automatic snapshot %q was not pruned: %v", name, err)
		}
	}
	for _, path := range []string{userInAutoDir, userInDataDir} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("user backup %q was pruned: %v", path, err)
		}
		if string(raw) != "user" {
			t.Fatalf("user backup %q was modified: %q", path, raw)
		}
	}
}

func automaticSnapshots(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, backup.AutoDirName))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var found []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, backup.AutoPrefix) || !strings.HasSuffix(name, backup.AutoSuffix) {
			continue
		}
		found = append(found, filepath.Join(dir, backup.AutoDirName, name))
	}
	sort.Strings(found)
	return found
}

func readArchiveManifest(t *testing.T, archive string) backup.Manifest {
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
