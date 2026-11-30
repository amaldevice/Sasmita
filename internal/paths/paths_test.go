package paths_test

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/paths"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func TestEnsureEnvHomeWinsAndSkipsMigration(t *testing.T) {
	root, _, legacy := isolateHome(t)
	legacyDB := writeLegacy(t, legacy)
	custom := filepath.Join(root, "custom-home")
	t.Setenv(paths.EnvHome, custom)

	got, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	want := paths.Layout{
		Home:             custom,
		DB:               filepath.Join(custom, "sasmita.db"),
		Config:           filepath.Join(custom, "config.json"),
		Artifacts:        filepath.Join(custom, "artifacts"),
		Media:            filepath.Join(custom, "media"),
		AutomaticBackups: filepath.Join(custom, "automatic-backups"),
	}
	if got != want {
		t.Fatalf("layout = %+v, want %+v", got, want)
	}
	assertFileExists(t, filepath.Join(custom, paths.Marker))
	assertFileExists(t, legacyDB)
}

func TestEnsureRejectsRelativeEnvHome(t *testing.T) {
	isolateHome(t)
	t.Setenv(paths.EnvHome, filepath.Join("relative", "home"))
	if _, err := paths.Ensure(); err == nil {
		t.Fatal("relative SASMITA_HOME was accepted")
	}
}

func TestEnsureExistingHomeWithoutMarkerStillMigrates(t *testing.T) {
	_, home, legacy := isolateHome(t)
	if err := os.MkdirAll(home, 0o700); err != nil {
		t.Fatal(err)
	}
	currentDB := filepath.Join(home, "sasmita.db")
	writeFile(t, currentDB, []byte("current database"))
	newer := time.Now().Add(time.Hour)
	if err := os.Chtimes(currentDB, newer, newer); err != nil {
		t.Fatal(err)
	}
	legacyDB := writeLegacy(t, legacy)
	before := mustRead(t, legacyDB)

	got, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if got.Home != home || got.DB != filepath.Join(home, "sasmita.db") {
		t.Fatalf("layout = %+v, want home %s", got, home)
	}
	assertFileContents(t, legacyDB, before)
	// A directory left by a failed marker write must still get its one-time
	// migration; only the marker itself skips it.
	assertFileExists(t, filepath.Join(home, paths.Marker))
	assertFileContents(t, filepath.Join(home, "sasmita.db"), "current database")
}

func TestEnsureHomeWithMarkerSkipsMigration(t *testing.T) {
	_, home, legacy := isolateHome(t)
	marker := filepath.Join(home, paths.Marker)
	writeFile(t, marker, []byte("already migrated"))
	legacyDB := writeLegacy(t, legacy)

	got, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if got.Home != home {
		t.Fatalf("home = %q, want %q", got.Home, home)
	}
	assertFileContents(t, marker, "already migrated")
	assertFileExists(t, legacyDB)
	if archives := automaticArchives(t, filepath.Join(home, "automatic-backups")); len(archives) != 0 {
		t.Fatalf("migration wrote backups into an already migrated home: %q", archives)
	}
}

func TestEnsureMigratesLegacyIntoNewHome(t *testing.T) {
	_, home, legacy := isolateHome(t)
	legacyDB := writeLegacy(t, legacy)

	got, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if got.Home != home {
		t.Fatalf("home = %q, want %q", got.Home, home)
	}
	assertFileExists(t, filepath.Join(home, paths.Marker))
	assertFileExists(t, filepath.Join(home, "sasmita.db"))
	assertFileContents(t, filepath.Join(home, "artifacts", "a1", "payload"), "artifact bytes")
	assertFileContents(t, filepath.Join(home, "media", "ab", "payload"), "media bytes")
	assertFileContents(t, filepath.Join(home, "config.json"), `{"providers":{}}`)
	if archives := automaticArchives(t, filepath.Join(home, "automatic-backups")); len(archives) != 1 {
		t.Fatalf("automatic backups = %q, want exactly one migration snapshot", archives)
	}
	// The legacy directory is the safety net: migration never deletes it.
	assertFileExists(t, legacyDB)
	assertFileContents(t, filepath.Join(legacy, "artifacts", "a1", "payload"), "artifact bytes")
}

func TestEnsureMigratesConfigOnlyLegacyWithBackup(t *testing.T) {
	_, home, legacy := isolateHome(t)
	writeFile(t, filepath.Join(legacy, "config.json"), []byte(`{"providers":{}}`))

	if _, err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}
	assertFileContents(t, filepath.Join(home, "config.json"), `{"providers":{}}`)
	assertFileExists(t, filepath.Join(home, "automatic-backups", "pre-migration-config.json"))
	if archives := automaticArchives(t, filepath.Join(home, "automatic-backups")); len(archives) != 1 {
		t.Fatalf("automatic backups = %q, want one archive", archives)
	}
}

func TestEnsureFreshInstallCreatesHome(t *testing.T) {
	_, home, legacy := isolateHome(t)

	got, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	want := paths.Layout{
		Home:             home,
		DB:               filepath.Join(home, "sasmita.db"),
		Config:           filepath.Join(home, "config.json"),
		Artifacts:        filepath.Join(home, "artifacts"),
		Media:            filepath.Join(home, "media"),
		AutomaticBackups: filepath.Join(home, "automatic-backups"),
	}
	if got != want {
		t.Fatalf("layout = %+v, want %+v", got, want)
	}
	info, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Fatalf("home mode = %o, want 700", info.Mode().Perm())
	}
	assertNotExist(t, legacy)
	assertFileExists(t, filepath.Join(home, paths.Marker))
	for _, dir := range []string{"artifacts", "media", "automatic-backups"} {
		info, err := os.Stat(filepath.Join(home, dir))
		if err != nil || !info.IsDir() {
			t.Fatalf("fresh home is missing %s directory (err %v)", dir, err)
		}
	}
}

func TestEnsureDBOverrideKeepsDataBesideDB(t *testing.T) {
	root, home, _ := isolateHome(t)
	override := filepath.Join(root, "elsewhere", "custom.db")
	t.Setenv(paths.EnvDB, override)

	got, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	data := filepath.Dir(override)
	want := paths.Layout{
		Home:             home,
		DB:               override,
		Config:           filepath.Join(home, "config.json"),
		Artifacts:        filepath.Join(data, "artifacts"),
		Media:            filepath.Join(data, "media"),
		AutomaticBackups: filepath.Join(data, "automatic-backups"),
	}
	if got != want {
		t.Fatalf("layout = %+v, want %+v", got, want)
	}
}

func TestEnsureConfigPrecedence(t *testing.T) {
	t.Run("env override", func(t *testing.T) {
		root, _, _ := isolateHome(t)
		custom := filepath.Join(root, "custom-config.json")
		t.Setenv(paths.EnvConfig, custom)
		got, err := paths.Ensure()
		if err != nil {
			t.Fatal(err)
		}
		if got.Config != custom {
			t.Fatalf("config = %q, want %q", got.Config, custom)
		}
	})

	t.Run("project local", func(t *testing.T) {
		_, _, _ = isolateHome(t)
		project := t.TempDir()
		t.Chdir(project)
		writeFile(t, filepath.Join(project, ".sasmita", "config.json"), []byte("{}"))
		got, err := paths.Ensure()
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(".sasmita", "config.json"); got.Config != want {
			t.Fatalf("config = %q, want %q", got.Config, want)
		}
	})

	t.Run("home default", func(t *testing.T) {
		_, home, _ := isolateHome(t)
		got, err := paths.Ensure()
		if err != nil {
			t.Fatal(err)
		}
		if want := filepath.Join(home, "config.json"); got.Config != want {
			t.Fatalf("config = %q, want %q", got.Config, want)
		}
	})
}

func TestEnsureBackupFailureChangesNothing(t *testing.T) {
	_, home, legacy := isolateHome(t)
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	corrupt := []byte("this is not a sqlite database")
	writeFile(t, filepath.Join(legacy, "sasmita.db"), corrupt)
	writeFile(t, filepath.Join(legacy, "artifacts", "a1", "payload"), []byte("artifact bytes"))
	writeFile(t, filepath.Join(legacy, "media", "ab", "payload"), []byte("media bytes"))
	writeFile(t, filepath.Join(legacy, "config.json"), []byte("{}"))

	if _, err := paths.Ensure(); err == nil {
		t.Fatal("Ensure succeeded despite a failed legacy backup")
	}
	assertFileContents(t, filepath.Join(legacy, "sasmita.db"), string(corrupt))
	assertFileContents(t, filepath.Join(legacy, "artifacts", "a1", "payload"), "artifact bytes")
	assertNotExist(t, filepath.Join(home, paths.Marker))
	assertNotExist(t, filepath.Join(home, "sasmita.db"))
	assertNotExist(t, filepath.Join(home, "artifacts", "a1", "payload"))
	if archives := automaticArchives(t, filepath.Join(home, "automatic-backups")); len(archives) != 0 {
		t.Fatalf("failed backup left archives in the new home: %q", archives)
	}
}

func TestEnsureMarkerPreventsSecondMigration(t *testing.T) {
	_, home, legacy := isolateHome(t)
	writeLegacy(t, legacy)
	if _, err := paths.Ensure(); err != nil {
		t.Fatal(err)
	}

	// An edit in the legacy directory after migration must never leak into the
	// new home: the marker means the one-time migration is already done.
	payload := filepath.Join(legacy, "artifacts", "a1", "payload")
	future := time.Now().Add(time.Hour)
	if err := os.WriteFile(payload, []byte("changed after migration"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(payload, future, future); err != nil {
		t.Fatal(err)
	}
	first, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	second, err := paths.Ensure()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("layout changed after migration: %+v vs %+v", first, second)
	}
	assertFileContents(t, filepath.Join(home, "artifacts", "a1", "payload"), "artifact bytes")
	if archives := automaticArchives(t, filepath.Join(home, "automatic-backups")); len(archives) != 1 {
		t.Fatalf("automatic backups = %q, want one", archives)
	}
}

// isolateHome points both app homes at a fresh temp directory without touching
// the developer's real configuration. XDG_CONFIG_HOME covers Linux; HOME covers
// NewHome on every platform and UserConfigDir on macOS.
func isolateHome(t *testing.T) (root, home, legacy string) {
	t.Helper()
	root = t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg"))
	t.Setenv(paths.EnvHome, "")
	t.Setenv(paths.EnvDB, "")
	t.Setenv(paths.EnvConfig, "")
	var err error
	home, err = paths.NewHome()
	if err != nil {
		t.Fatal(err)
	}
	legacy, err = paths.LegacyHome()
	if err != nil {
		t.Fatal(err)
	}
	return root, home, legacy
}

func writeLegacy(t *testing.T, legacy string) string {
	t.Helper()
	if err := os.MkdirAll(legacy, 0o700); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(legacy, "sasmita.db")
	conn, err := sqlite.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Migrate(conn); err != nil {
		_ = conn.Close()
		t.Fatal(err)
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(legacy, "artifacts", "a1", "payload"), []byte("artifact bytes"))
	writeFile(t, filepath.Join(legacy, "media", "ab", "payload"), []byte("media bytes"))
	writeFile(t, filepath.Join(legacy, "config.json"), []byte(`{"providers":{}}`))
	return db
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

func mustRead(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func assertFileExists(t *testing.T, path string) {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat %s: %v", path, err)
	}
	if info.IsDir() {
		t.Fatalf("%s is a directory, want a file", path)
	}
}

func assertFileContents(t *testing.T, path, want string) {
	t.Helper()
	got := mustRead(t, path)
	if got != want {
		t.Fatalf("%s = %q, want %q", path, got, want)
	}
}

func assertNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stat %s = %v, want not-exist", path, err)
	}
}

func automaticArchives(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), "auto-") && strings.HasSuffix(entry.Name(), ".tar.gz") {
			names = append(names, entry.Name())
		}
	}
	return names
}
