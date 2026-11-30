package backup_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func TestRestoreRefusesCorruptedArchive(t *testing.T) {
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
	archive := filepath.Join(dir, "backup.tar.gz")
	if _, err := backup.NewService(paths).Snapshot(db, archive); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(archive)
	if err != nil {
		t.Fatal(err)
	}
	// Corrupt the gzip magic deterministically; a mid-stream byte can land in
	// ignored padding and make this test flaky.
	raw[0] ^= 0xff
	if err := os.WriteFile(archive, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := backup.NewService(paths).Restore(archive); !errors.Is(err, backup.ErrInvalidArchive) {
		t.Fatalf("restore error = %v, want ErrInvalidArchive", err)
	}
	// A refused archive must leave the live database intact and usable.
	var version int
	if err := db.QueryRow(`SELECT COALESCE(MAX(version), 0) FROM schema_migrations`).Scan(&version); err != nil {
		t.Fatalf("live database was disturbed by a failed restore: %v", err)
	}
	if version != migrations.Latest {
		t.Fatalf("live schema version = %d, want %d", version, migrations.Latest)
	}
}

func TestRestoreRejectsTraversalEntry(t *testing.T) {
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	archive := filepath.Join(dir, "evil.tar.gz")
	sum := sha256.Sum256([]byte("escape"))
	manifest := backup.Manifest{
		Format:        backup.Format,
		SchemaVersion: migrations.Latest,
		AppVersion:    "test",
		Files:         map[string]string{"../escape.txt": hex.EncodeToString(sum[:])},
	}
	writeTestArchive(t, archive, map[string]string{"../escape.txt": "escape"}, manifest)

	if _, err := backup.NewService(paths).Restore(archive); !errors.Is(err, backup.ErrInvalidArchive) {
		t.Fatalf("restore error = %v, want ErrInvalidArchive", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "escape.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive entry escaped the staging directory: %v", err)
	}
}

func TestUsageSeparatesHistoryArtifactsAndMedia(t *testing.T) {
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	writeFile(t, paths.DB, bytes.Repeat([]byte("d"), 100))
	writeFile(t, filepath.Join(paths.Artifacts, "abc", "meta.json"), bytes.Repeat([]byte("a"), 5))
	writeFile(t, filepath.Join(paths.Media, "ab", "abcdef"), bytes.Repeat([]byte("m"), 7))

	usage, err := backup.NewService(paths).Usage()
	if err != nil {
		t.Fatal(err)
	}
	if usage.HistoryBytes != 100 || usage.ArtifactsBytes != 5 || usage.MediaBytes != 7 || usage.TotalBytes != 112 {
		t.Fatalf("usage = %+v", usage)
	}
}

func writeTestArchive(t *testing.T, path string, entries map[string]string, manifest backup.Manifest) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		data := []byte(entries[name])
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: backup.ManifestName, Mode: 0o600, Size: int64(len(raw))}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}
