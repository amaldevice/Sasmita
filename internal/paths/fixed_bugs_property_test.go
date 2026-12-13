package paths_test

import (
	"archive/tar"
	"compress/gzip"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/amaldevice/sasmita/internal/paths"
)

type legacyTreeSpec struct {
	HasDB     bool
	HasConfig bool
	HasArt    bool
	NewerDest bool
	Nonce     string
}

func (legacyTreeSpec) Generate(r *rand.Rand, _ int) reflect.Value {
	letters := "abcdef0123456789"
	buf := make([]byte, 6)
	for i := range buf {
		buf[i] = letters[r.Intn(len(letters))]
	}
	return reflect.ValueOf(legacyTreeSpec{
		HasDB:     r.Intn(2) == 0,
		HasConfig: r.Intn(2) == 0,
		HasArt:    r.Intn(2) == 0,
		NewerDest: r.Intn(2) == 0,
		Nonce:     string(buf),
	})
}

func readTarEntries(t *testing.T, tarGzPath string) map[string]bool {
	t.Helper()
	f, err := os.Open(tarGzPath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	entries := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		entries[hdr.Name] = true
	}
	return entries
}

// Bug fix 0d16b5a: legacy home migration must back up config-only installs too,
// preserve pre-migration-config.json iff config.json existed, and never overwrite
// newer existing destination files when migrating artifacts.
func TestPropertyLegacyMigrationBackupAndPreservation(t *testing.T) {
	for i := 0; i < 20; i++ {
		var spec legacyTreeSpec
		r := rand.New(rand.NewSource(int64(i + 1)))
		spec = legacyTreeSpec{}.Generate(r, 0).Interface().(legacyTreeSpec)
		if !spec.HasDB && !spec.HasConfig {
			// Ensure at least one recognized legacy marker (db or config) exists.
			spec.HasConfig = true
		}

		t.Run(spec.Nonce, func(t *testing.T) {
			_, home, legacy := isolateHome(t)
			if err := os.MkdirAll(legacy, 0o700); err != nil {
				t.Fatal(err)
			}
			if spec.HasDB {
				writeLegacy(t, legacy)
			}
			cfgBody := `{"nonce":"` + spec.Nonce + `"}`
			if spec.HasConfig {
				writeFile(t, filepath.Join(legacy, "config.json"), []byte(cfgBody))
			} else {
				_ = os.Remove(filepath.Join(legacy, "config.json"))
			}
			artRel := filepath.Join("artifacts", "a2", "payload")
			if spec.HasArt {
				writeFile(t, filepath.Join(legacy, artRel), []byte("legacy-"+spec.Nonce))
			}
			destArt := filepath.Join(home, artRel)
			if spec.NewerDest && spec.HasArt {
				writeFile(t, destArt, []byte("dest-kept-"+spec.Nonce))
			}

			layout, err := paths.Ensure()
			if err != nil {
				t.Fatal(err)
			}
			if layout.Home != home {
				t.Fatalf("home = %q, want %q", layout.Home, home)
			}

			// Exactly one pre-migration automatic backup archive must be created.
			archives := automaticArchives(t, filepath.Join(home, "automatic-backups"))
			if len(archives) != 1 {
				t.Fatalf("archives = %v, want 1", archives)
			}
			_ = readTarEntries(t, filepath.Join(home, "automatic-backups", archives[0]))
			preCfg := filepath.Join(home, "automatic-backups", "pre-migration-config.json")
			if spec.HasConfig {
				assertFileContents(t, preCfg, cfgBody)
			} else {
				assertNotExist(t, preCfg)
			}
			if spec.HasArt && spec.NewerDest {
				assertFileContents(t, destArt, "dest-kept-"+spec.Nonce)
			} else if spec.HasArt {
				assertFileContents(t, destArt, "legacy-"+spec.Nonce)
			}

			// Running Ensure a second time must be idempotent (no duplicate backup).
			if _, err := paths.Ensure(); err != nil {
				t.Fatal(err)
			}
			if got := automaticArchives(t, filepath.Join(home, "automatic-backups")); len(got) != 1 {
				t.Fatalf("second Ensure archives = %v, want still 1", got)
			}
		})
	}
}
