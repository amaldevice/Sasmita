package backup

import (
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func previousTestPaths(t *testing.T) Paths {
	t.Helper()
	dir := t.TempDir()
	return Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
}

// seedPreviousDB writes a migrated database carrying one conversation titled
// title at dest, as a restore interrupted between its two renames leaves it.
func seedPreviousDB(t *testing.T, dest, title string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(dest)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('c1', '', ?, '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`, title); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		_ = os.Remove(dest + suffix)
	}
}

func previousTitle(t *testing.T, db *sql.DB) string {
	t.Helper()
	var title string
	err := db.QueryRow(`SELECT title FROM conversations WHERE id = 'c1'`).Scan(&title)
	if errors.Is(err, sql.ErrNoRows) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return title
}

func TestPreviousRecoveryRestoresMissingDB(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB+".previous", "before")

	db, err := NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := previousTitle(t, db); got != "before" {
		t.Fatalf("recovered title = %q, want %q", got, "before")
	}
	if _, err := os.Lstat(paths.DB + ".previous"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf(".previous copy still present after recovery: %v", err)
	}
}

func TestPreviousRecoveryKeepsActiveDBWhenBothExist(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB, "active")
	seedPreviousDB(t, paths.DB+".previous", "previous")

	db, err := NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := previousTitle(t, db); got != "active" {
		t.Fatalf("title = %q, want the active database %q", got, "active")
	}
	if _, err := os.Lstat(paths.DB + ".previous"); err != nil {
		t.Fatalf(".previous copy must be left untouched when the active database exists: %v", err)
	}
}

func TestPreviousRecoveryFreshInstallCreatesDB(t *testing.T) {
	paths := previousTestPaths(t)

	db, err := NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if version, err := migrations.Version(db); err != nil {
		t.Fatal(err)
	} else if version != migrations.Latest {
		t.Fatalf("schema version = %d, want %d", version, migrations.Latest)
	}
	if got := previousTitle(t, db); got != "" {
		t.Fatalf("fresh install title = %q, want empty", got)
	}
}

func TestPreviousRecoveryRenameFailureStopsStartup(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB+".previous", "before")

	svc := NewService(paths)
	svc.renamePrevious = func(oldpath, newpath string) error {
		return errors.New("rename boom")
	}
	db, err := svc.OpenWithAutoSnapshot()
	if !errors.Is(err, ErrPreviousRecoveryFailed) {
		t.Fatalf("startup error = %v, want ErrPreviousRecoveryFailed", err)
	}
	if db != nil {
		t.Fatal("startup must not hand back a database when recovery fails")
	}
	if _, err := os.Lstat(paths.DB + ".previous"); err != nil {
		t.Fatalf("recovery copy must survive a failed rename: %v", err)
	}
	if _, err := os.Lstat(paths.DB); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("no empty database may be created when recovery fails, stat err = %v", err)
	}
}

func TestPreviousRecoveryIsIdempotentOnSecondStartup(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB+".previous", "before")

	db, err := NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	if got := previousTitle(t, db); got != "before" {
		t.Fatalf("first startup title = %q, want %q", got, "before")
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db2, err := NewService(paths).Open()
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	if got := previousTitle(t, db2); got != "before" {
		t.Fatalf("second startup title = %q, want %q", got, "before")
	}
}

func TestPreviousRecoveryRestoresArtifactsAndMediaWithoutActiveDirs(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB+".previous", "before")
	// paths.Ensure creates the active directories empty before startup opens
	// the database; an empty active directory must not shadow the copy.
	for _, dir := range []string{paths.Artifacts, paths.Media} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	writePreviousTestFile(t, filepath.Join(paths.Artifacts+".previous", "marker.txt"), "artifact-data")
	writePreviousTestFile(t, filepath.Join(paths.Media+".previous", "marker.txt"), "media-data")

	db, err := NewService(paths).OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if got := previousTitle(t, db); got != "before" {
		t.Fatalf("title = %q, want %q", got, "before")
	}
	for path, want := range map[string]string{
		filepath.Join(paths.Artifacts, "marker.txt"): "artifact-data",
		filepath.Join(paths.Media, "marker.txt"):     "media-data",
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(raw) != want {
			t.Fatalf("%s = %q, want %q", path, raw, want)
		}
	}
	for _, previous := range []string{paths.Artifacts + ".previous", paths.Media + ".previous"} {
		if _, err := os.Lstat(previous); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still present after recovery: %v", previous, err)
		}
	}
}

// A leftover copy beside a live database must neither block restores forever
// nor be deleted: the restore sets it aside under a name that still opens as a
// database, sidecar included.
func TestRestoreKeepsLeftoverPreviousAndProceeds(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB, "archived")
	svc := NewService(paths)
	db, err := svc.OpenWithAutoSnapshot()
	if err != nil {
		t.Fatal(err)
	}
	defer svc.Close()
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := svc.Snapshot(db, archive); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE conversations SET title = 'newer' WHERE id = 'c1'`); err != nil {
		t.Fatal(err)
	}
	seedPreviousDB(t, paths.DB+".previous", "leftover")
	writePreviousTestFile(t, filepath.Join(paths.Artifacts+".previous", "a.txt"), "leftover artifact")

	if _, err := svc.Restore(archive); err != nil {
		t.Fatalf("restore with a leftover .previous copy: %v", err)
	}
	if got := previousTitle(t, svc.DB()); got != "archived" {
		t.Fatalf("live title = %q, want %q", got, "archived")
	}
	kept, err := filepath.Glob(paths.DB + ".kept-*")
	if err != nil || len(kept) != 1 {
		t.Fatalf("kept database copies = %v (%v), want exactly one", kept, err)
	}
	old, err := sqlite.Open(kept[0])
	if err != nil {
		t.Fatal(err)
	}
	defer old.Close()
	if got := previousTitle(t, old); got != "leftover" {
		t.Fatalf("kept copy title = %q, want %q", got, "leftover")
	}
	files, _ := filepath.Glob(filepath.Join(paths.Artifacts+".kept-*", "a.txt"))
	if len(files) != 1 {
		t.Fatalf("kept artifact files = %v, want exactly one", files)
	}
	if _, err := svc.Restore(archive); err != nil {
		t.Fatalf("second restore: %v", err)
	}
}

// While a restore journal is unsettled, or the live database is gone, the
// ".previous" copy may be the only way back: a new restore is refused with an
// error distinct from a damaged archive, and the copy is not touched.
func TestRestoreRefusesUntilStartupRecoveryRan(t *testing.T) {
	for name, strand := range map[string]func(t *testing.T, paths Paths){
		"unsettled journal": func(t *testing.T, paths Paths) {
			writePreviousTestFile(t, filepath.Join(filepath.Dir(paths.DB), JournalName), "{}")
		},
		"live database missing": func(t *testing.T, paths Paths) {
			if err := os.Remove(paths.DB); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			paths := previousTestPaths(t)
			seedPreviousDB(t, paths.DB, "active")
			svc := NewService(paths)
			db, err := svc.OpenWithAutoSnapshot()
			if err != nil {
				t.Fatal(err)
			}
			archive := filepath.Join(t.TempDir(), "backup.tar.gz")
			if _, err := svc.Snapshot(db, archive); err != nil {
				t.Fatal(err)
			}
			if err := svc.Close(); err != nil {
				t.Fatal(err)
			}
			writePreviousTestFile(t, paths.DB+".previous", "precious-old-copy")
			strand(t, paths)

			if _, err := NewService(paths).Restore(archive); !errors.Is(err, ErrRestoreNeedsRestart) {
				t.Fatalf("restore error = %v, want ErrRestoreNeedsRestart", err)
			}
			raw, err := os.ReadFile(paths.DB + ".previous")
			if err != nil || string(raw) != "precious-old-copy" {
				t.Fatalf(".previous copy = %q (%v), want it untouched", raw, err)
			}
		})
	}
}

func writePreviousTestFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
}
