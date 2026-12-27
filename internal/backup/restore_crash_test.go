package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// crashSentinel is panicked by crashInjector at the chosen step. It is
// recovered at the test boundary and the Service is then discarded, exactly
// as a dead process would leave its files behind. The defers inside Restore
// (handle reset, staging removal) only touch memory and the staging dir --
// never live paths, ".previous" copies or the journal -- so a panic here
// exercises the same file states a real crash leaves.
type crashSentinel struct{}

type crashInjector struct {
	crashAt int // 1-based count over all steps; 0 = never crash
	calls   []string
}

func (in *crashInjector) hook(step string) error {
	in.calls = append(in.calls, step)
	if in.crashAt > 0 && len(in.calls) == in.crashAt {
		panic(crashSentinel{})
	}
	return nil
}

// runCrashCall runs fn and reports whether it died by crashSentinel.
func runCrashCall(fn func()) (crashed bool) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crashSentinel); ok {
				crashed = true
				return
			}
			panic(r)
		}
	}()
	fn()
	return false
}

// crashTemplate builds closed files: live paths hold the old generation and
// the archive holds the new generation, each marked distinctly so a mixed
// generation is visible. omitArtifacts drops the live artifacts tree.
func crashTemplate(t *testing.T, omitArtifacts bool) (Paths, string) {
	t.Helper()
	srcPaths := previousTestPaths(t)
	svc := NewService(srcPaths)
	db, err := svc.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('c1', '', 'new-gen', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	writePreviousTestFile(t, filepath.Join(srcPaths.Artifacts, "marker.txt"), "new-artifact")
	writePreviousTestFile(t, filepath.Join(srcPaths.Media, "marker.txt"), "new-media")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := svc.Snapshot(db, archive); err != nil {
		t.Fatal(err)
	}
	if err := svc.Close(); err != nil {
		t.Fatal(err)
	}

	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB, "old-gen")
	if !omitArtifacts {
		writePreviousTestFile(t, filepath.Join(paths.Artifacts, "marker.txt"), "old-artifact")
	}
	writePreviousTestFile(t, filepath.Join(paths.Media, "marker.txt"), "old-media")
	return paths, archive
}

func cloneCrashTemplate(t *testing.T, src Paths, archive string) (Paths, string) {
	t.Helper()
	dir := t.TempDir()
	dst := Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	if _, err := os.Lstat(src.DB); err == nil {
		copyFile(t, src.DB, dst.DB)
	}
	for _, tc := range []struct{ from, to string }{{src.Artifacts, dst.Artifacts}, {src.Media, dst.Media}} {
		if _, err := os.Lstat(tc.from); err == nil {
			if err := copyTree(tc.to, tc.from); err != nil {
				t.Fatal(err)
			}
		}
	}
	arch := filepath.Join(t.TempDir(), "backup.tar.gz")
	copyFile(t, archive, arch)
	return dst, arch
}

func probeRestoreSteps(t *testing.T, tpl Paths, archive string) []string {
	t.Helper()
	paths, arch := cloneCrashTemplate(t, tpl, archive)
	svc := NewService(paths)
	inj := &crashInjector{}
	svc.swapStepHook = inj.hook
	if _, err := svc.Restore(arch); err != nil {
		t.Fatalf("probe restore: %v", err)
	}
	_ = svc.Close()
	if len(inj.calls) == 0 {
		t.Fatal("probe restore recorded no steps")
	}
	return append([]string(nil), inj.calls...)
}

func commitStepIndex(steps []string) int {
	for i, s := range steps {
		if s == "journal-commit" {
			return i
		}
	}
	return -1
}

// expectedGeneration: a crash before/at the commit step is uncommitted and
// must roll back to old; a crash after it must stay new. Without a commit
// step (pre-journal code) either unified generation checks the invariant.
func expectedGeneration(crashIdx, commitIdx int) string {
	if commitIdx < 0 {
		return "either"
	}
	if crashIdx > commitIdx {
		return "new"
	}
	return "old"
}

// assertCrashedGeneration checks every path belongs to one generation, the
// exact one wanted (unless "either"), no empty database was fabricated, and
// no recovery leftovers remain.
func assertCrashedGeneration(t *testing.T, dbTitle string, paths Paths, want string, omitArtifacts bool) {
	t.Helper()
	genOfTitle := map[string]string{"old-gen": "old", "new-gen": "new"}
	gen, ok := genOfTitle[dbTitle]
	if !ok {
		t.Fatalf("db title = %q, want one generation's marker (empty/missing database?)", dbTitle)
	}
	if want != "either" && gen != want {
		t.Fatalf("generation = %s (title %q), want %s", gen, dbTitle, want)
	}
	artMarker := rollbackReadMarker(t, filepath.Join(paths.Artifacts, "marker.txt"))
	medMarker := rollbackReadMarker(t, filepath.Join(paths.Media, "marker.txt"))
	switch gen {
	case "old":
		if omitArtifacts {
			if _, err := os.Lstat(paths.Artifacts); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("previously absent artifacts path exists after rollback (marker %q, stat err = %v)", artMarker, err)
			}
		} else if artMarker != "old-artifact" {
			t.Fatalf("mixed generation: artifacts marker = %q, db is old-gen", artMarker)
		}
		if medMarker != "old-media" {
			t.Fatalf("mixed generation: media marker = %q, db is old-gen", medMarker)
		}
	case "new":
		if artMarker != "new-artifact" {
			t.Fatalf("mixed generation: artifacts marker = %q, db is new-gen", artMarker)
		}
		if medMarker != "new-media" {
			t.Fatalf("mixed generation: media marker = %q, db is new-gen", medMarker)
		}
	}
	for _, live := range []string{paths.DB, paths.DB + "-wal", paths.DB + "-shm", paths.Artifacts, paths.Media} {
		if _, err := os.Lstat(live + ".previous"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s.previous still exists after completed recovery (stat err = %v)", live, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(paths.DB), "restore.journal.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("restore journal still exists after completed recovery (stat err = %v)", err)
	}
}

func crashRestoreAt(t *testing.T, paths Paths, archive string, crashAt int) bool {
	t.Helper()
	svc := NewService(paths)
	inj := &crashInjector{crashAt: crashAt}
	svc.swapStepHook = inj.hook
	crashed := runCrashCall(func() {
		_, _ = svc.Restore(archive)
	})
	return crashed
}

func openRecovered(t *testing.T, paths Paths, inj *crashInjector) (string, bool) {
	t.Helper()
	svc := NewService(paths)
	if inj != nil {
		svc.swapStepHook = inj.hook
	}
	var title string
	var openErr error
	crashed := runCrashCall(func() {
		db, err := svc.Open()
		if err != nil {
			openErr = err
			return
		}
		defer db.Close()
		title = previousTitle(t, db)
	})
	if openErr != nil {
		return "", false
	}
	return title, crashed
}

// Crash at every file operation of the restore, then open a fresh service:
// the data must be one whole generation (old before commit, new after).
func TestRestoreCrashAtEveryStepRecoversOneGeneration(t *testing.T) {
	for _, omit := range []bool{false, true} {
		name := "all-paths-present"
		if omit {
			name = "artifacts-absent-before"
		}
		t.Run(name, func(t *testing.T) {
			tpl, archive := crashTemplate(t, omit)
			steps := probeRestoreSteps(t, tpl, archive)
			commitIdx := commitStepIndex(steps)
			for i, step := range steps {
				t.Run(step, func(t *testing.T) {
					paths, arch := cloneCrashTemplate(t, tpl, archive)
					if !crashRestoreAt(t, paths, arch, i+1) {
						t.Fatalf("restore did not crash at step %q", step)
					}
					title, _ := openRecovered(t, paths, nil)
					assertCrashedGeneration(t, title, paths, expectedGeneration(i, commitIdx), omit)
				})
			}
		})
	}
}

// For every restore crash point, crash again at every recovery step, then
// open once more: repeated recovery must converge to the same generation.
// Both the all-paths-present and the artifacts-absent-before variants are
// covered so the path-absent rollback recovery is exercised too.
func TestRestoreCrashDuringRecoveryRecoversOneGeneration(t *testing.T) {
	for _, omit := range []bool{false, true} {
		name := "all-paths-present"
		if omit {
			name = "artifacts-absent-before"
		}
		t.Run(name, func(t *testing.T) {
			tpl, archive := crashTemplate(t, omit)
			steps := probeRestoreSteps(t, tpl, archive)
			commitIdx := commitStepIndex(steps)
			for i, step := range steps {
				t.Run(step, func(t *testing.T) {
					// Probe this crash state's recovery steps.
					paths, arch := cloneCrashTemplate(t, tpl, archive)
					if !crashRestoreAt(t, paths, arch, i+1) {
						t.Fatalf("restore did not crash at step %q", step)
					}
					rec := &crashInjector{}
					title, _ := openRecovered(t, paths, rec)
					if len(rec.calls) == 0 {
						// Crash before the journal was written: nothing moved, so
						// there is no recovery step to crash at; the recovered
						// generation is still checked.
						assertCrashedGeneration(t, title, paths, expectedGeneration(i, commitIdx), omit)
						return
					}
					want := expectedGeneration(i, commitIdx)
					for j, recStep := range rec.calls {
						t.Run("recover-"+recStep, func(t *testing.T) {
							p2, a2 := cloneCrashTemplate(t, tpl, archive)
							if !crashRestoreAt(t, p2, a2, i+1) {
								t.Fatalf("restore did not crash at step %q", step)
							}
							crashInj := &crashInjector{crashAt: j + 1}
							_, crashed := openRecovered(t, p2, crashInj)
							if !crashed {
								t.Fatalf("recovery did not crash at step %q after restore crash at %q", recStep, step)
							}
							title2, _ := openRecovered(t, p2, nil)
							assertCrashedGeneration(t, title2, p2, want, omit)
						})
					}
				})
			}
		})
	}
}

// A truncated/corrupt journal: startup must stop, guess nothing, delete no
// copy and fabricate no empty database.
func TestCorruptRestoreJournalStopsStartup(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB+".previous", "before")
	journal := filepath.Join(filepath.Dir(paths.DB), "restore.journal.json")
	if err := os.WriteFile(journal, []byte(`{"format":"sasmita-restore-journal/1","entries":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := NewService(paths).Open()
	if err == nil {
		if db != nil {
			db.Close()
		}
		t.Fatal("startup opened a database despite a corrupt restore journal")
	}
	if !strings.Contains(err.Error(), "journal") {
		t.Fatalf("startup error = %v, want it to name the journal", err)
	}
	if _, err := os.Lstat(paths.DB + ".previous"); err != nil {
		t.Fatalf("recovery copy was deleted despite corrupt journal: %v", err)
	}
	if _, err := os.Lstat(paths.DB); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an empty database was created despite corrupt journal (stat err = %v)", err)
	}
	if raw, err := os.ReadFile(journal); err != nil || !strings.Contains(string(raw), "entries") {
		t.Fatalf("corrupt journal was altered (err=%v, raw=%q)", err, raw)
	}
}

// Legacy state from before the journal (#268): stranded ".previous" copies
// with no journal still recover at startup.
func TestLegacyPreviousWithoutJournalStillRecovers(t *testing.T) {
	paths := previousTestPaths(t)
	seedPreviousDB(t, paths.DB+".previous", "before")
	writePreviousTestFile(t, filepath.Join(paths.Artifacts+".previous", "marker.txt"), "artifact-data")
	writePreviousTestFile(t, filepath.Join(paths.Media+".previous", "marker.txt"), "media-data")

	title, _ := openRecovered(t, paths, nil)
	if title != "before" {
		t.Fatalf("legacy recovery title = %q, want %q", title, "before")
	}
	if got := rollbackReadMarker(t, filepath.Join(paths.Artifacts, "marker.txt")); got != "artifact-data" {
		t.Fatalf("legacy artifacts marker = %q, want artifact-data", got)
	}
	if got := rollbackReadMarker(t, filepath.Join(paths.Media, "marker.txt")); got != "media-data" {
		t.Fatalf("legacy media marker = %q, want media-data", got)
	}
}
