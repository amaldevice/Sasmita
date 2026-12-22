package backup

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// swapInjectMode selects what the file-operation injector does at the chosen
// step. Only fail is implemented here (#269). Crash (#270) is reserved: the
// hook will panic with a sentinel instead of returning an error, so the test
// harness can discard the Service exactly as a dead process would leave it.
type swapInjectMode int

const (
	injectFail swapInjectMode = iota
	injectCrash
)

var errInjectedSwap = errors.New("injected swap failure")

// swapFailInjector fails the failAt-th forward swap step and, optionally, the
// failRollbackAt-th rollback step. Step names are recorded so tests enumerate
// the steps the code actually performs instead of hardcoding a count: a
// successful probe restore lists them, then each is failed in turn.
type swapFailInjector struct {
	mode           swapInjectMode
	failAt         int
	failRollbackAt int
	calls          []string
	rollbackCalls  int
}

func (in *swapFailInjector) hook(step string) error {
	if strings.HasPrefix(step, "rollback:") {
		in.rollbackCalls++
		if in.failRollbackAt > 0 && in.rollbackCalls == in.failRollbackAt {
			return errInjectedSwap
		}
		return nil
	}
	in.calls = append(in.calls, step)
	if in.mode == injectFail && in.failAt > 0 && len(in.calls) == in.failAt {
		return errInjectedSwap
	}
	return nil
}

type rollbackFixtureOpts struct {
	omitArtifacts bool
	omitMedia     bool
}

// setupRollbackFixture builds a live service whose data is the "old-gen"
// generation and an archive holding "new-gen". Options remove one live tree
// after the snapshot so a path that did not exist before the swap is covered.
func setupRollbackFixture(t *testing.T, opts rollbackFixtureOpts) (*Service, Paths, string) {
	t.Helper()
	paths := previousTestPaths(t)
	svc := NewService(paths)
	db, err := svc.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })
	if _, err := db.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('c1', '', 'new-gen', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	writePreviousTestFile(t, filepath.Join(paths.Artifacts, "marker.txt"), "new-artifact")
	writePreviousTestFile(t, filepath.Join(paths.Media, "marker.txt"), "new-media")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := svc.Snapshot(db, archive); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE conversations SET title = 'old-gen' WHERE id = 'c1'`); err != nil {
		t.Fatal(err)
	}
	writePreviousTestFile(t, filepath.Join(paths.Artifacts, "marker.txt"), "old-artifact")
	writePreviousTestFile(t, filepath.Join(paths.Media, "marker.txt"), "old-media")
	if opts.omitArtifacts {
		if err := os.RemoveAll(paths.Artifacts); err != nil {
			t.Fatal(err)
		}
	}
	if opts.omitMedia {
		if err := os.RemoveAll(paths.Media); err != nil {
			t.Fatal(err)
		}
	}
	return svc, paths, archive
}

func rollbackReadMarker(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func assertNoPreviousCopies(t *testing.T, paths Paths) {
	t.Helper()
	for _, live := range []string{paths.DB, paths.DB + "-wal", paths.DB + "-shm", paths.Artifacts, paths.Media} {
		if _, err := os.Lstat(live + ".previous"); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s.previous still exists after rollback (stat err = %v)", live, err)
		}
	}
}

// probeSwapSteps runs one successful restore with a recording injector and
// returns the forward swap steps in execution order.
func probeSwapSteps(t *testing.T, opts rollbackFixtureOpts) []string {
	t.Helper()
	svc, _, archive := setupRollbackFixture(t, opts)
	inj := &swapFailInjector{}
	svc.swapStepHook = inj.hook
	if _, err := svc.Restore(archive); err != nil {
		t.Fatalf("probe restore: %v", err)
	}
	if len(inj.calls) == 0 {
		t.Fatal("probe restore recorded no swap steps")
	}
	return inj.calls
}

func assertLiveOldGeneration(t *testing.T, svc *Service, paths Paths) {
	t.Helper()
	db := svc.DB()
	if db == nil {
		t.Fatal("service has no live handle after failed restore; app is unusable without restart")
	}
	if got := previousTitle(t, db); got != "old-gen" {
		t.Fatalf("live title = %q, want old generation %q", got, "old-gen")
	}
	// One read and one write must succeed without a restart.
	if _, err := db.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('after-rollback', '', 'still-usable', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
		t.Fatalf("write after failed restore: %v", err)
	}
	var title string
	if err := db.QueryRow(`SELECT title FROM conversations WHERE id = 'after-rollback'`).Scan(&title); err != nil {
		t.Fatalf("read-back after failed restore: %v", err)
	}
	if got := rollbackReadMarker(t, filepath.Join(paths.Artifacts, "marker.txt")); got != "old-artifact" {
		t.Fatalf("artifacts marker = %q, want old generation %q", got, "old-artifact")
	}
	if got := rollbackReadMarker(t, filepath.Join(paths.Media, "marker.txt")); got != "old-media" {
		t.Fatalf("media marker = %q, want old generation %q", got, "old-media")
	}
}

// journalCommitIndex returns the 0-based index of the commit step in a
// probed step list, or -1. Steps after it are post-commit (#270): failing one
// no longer rolls back, because a committed swap stays new and startup
// recovery finishes its cleanup instead.
func journalCommitIndex(steps []string) int {
	for i, step := range steps {
		if step == "journal-commit" {
			return i
		}
	}
	return -1
}

func assertLiveNewGeneration(t *testing.T, svc *Service, paths Paths) {
	t.Helper()
	db := svc.DB()
	if db == nil {
		t.Fatal("service has no live handle after committed restore")
	}
	if got := previousTitle(t, db); got != "new-gen" {
		t.Fatalf("live title = %q, want new generation %q", got, "new-gen")
	}
	if got := rollbackReadMarker(t, filepath.Join(paths.Artifacts, "marker.txt")); got != "new-artifact" {
		t.Fatalf("artifacts marker = %q, want %q", got, "new-artifact")
	}
	if got := rollbackReadMarker(t, filepath.Join(paths.Media, "marker.txt")); got != "new-media" {
		t.Fatalf("media marker = %q, want %q", got, "new-media")
	}
}

// A failure at every single pre-commit swap step returns database, artifacts
// and media to the old generation, keeps the app readable/writable, and
// leaves no recovery copies behind. A failure at a post-commit step
// (cleanup, journal removal) keeps the new generation live instead (#270).
func TestRestoreRollsBackEverySwapStep(t *testing.T) {
	steps := probeSwapSteps(t, rollbackFixtureOpts{})
	commitIdx := journalCommitIndex(steps)
	for i, step := range steps {
		t.Run(step, func(t *testing.T) {
			svc, paths, archive := setupRollbackFixture(t, rollbackFixtureOpts{})
			inj := &swapFailInjector{failAt: i + 1}
			svc.swapStepHook = inj.hook
			_, err := svc.Restore(archive)
			if commitIdx >= 0 && i > commitIdx {
				if err != nil {
					t.Fatalf("post-commit step %q failure = %v, want committed restore to succeed", step, err)
				}
				assertLiveNewGeneration(t, svc, paths)
				return
			}
			if !errors.Is(err, ErrSwapFailed) {
				t.Fatalf("restore error = %v, want ErrSwapFailed", err)
			}
			if errors.Is(err, ErrRollbackFailed) {
				t.Fatalf("restore error = %v, rollback itself must not fail here", err)
			}
			if errors.Is(err, ErrInvalidArchive) {
				t.Fatalf("restore error = %v, swap failure must be distinguishable from a damaged archive", err)
			}
			assertLiveOldGeneration(t, svc, paths)
			assertNoPreviousCopies(t, paths)
		})
	}
}

// A path that did not exist before the swap must not exist after rollback:
// the installed new copy is removed again. Every pre-commit swap step is
// failed in turn (like TestRestoreRollsBackEverySwapStep) so the rollback path
// is covered from every point, not just the commit step.
func TestRestoreRollbackRemovesPreviouslyAbsentPath(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts rollbackFixtureOpts
		path func(Paths) string
	}{
		{"artifacts", rollbackFixtureOpts{omitArtifacts: true}, func(p Paths) string { return p.Artifacts }},
		{"media", rollbackFixtureOpts{omitMedia: true}, func(p Paths) string { return p.Media }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steps := probeSwapSteps(t, tc.opts)
			commitIdx := journalCommitIndex(steps)
			for i, step := range steps {
				t.Run(step, func(t *testing.T) {
					svc, paths, archive := setupRollbackFixture(t, tc.opts)
					inj := &swapFailInjector{failAt: i + 1}
					svc.swapStepHook = inj.hook
					_, err := svc.Restore(archive)
					if commitIdx >= 0 && i > commitIdx {
						if err != nil {
							t.Fatalf("post-commit step %q failure = %v, want committed restore to succeed", step, err)
						}
						return
					}
					if !errors.Is(err, ErrSwapFailed) {
						t.Fatalf("restore error = %v, want ErrSwapFailed", err)
					}
					if _, err := os.Lstat(tc.path(paths)); !errors.Is(err, os.ErrNotExist) {
						t.Fatalf("previously absent path %s exists after rollback (stat err = %v)", tc.path(paths), err)
					}
					db := svc.DB()
					if db == nil {
						t.Fatal("service has no live handle after failed restore")
					}
					if got := previousTitle(t, db); got != "old-gen" {
						t.Fatalf("live title = %q, want %q", got, "old-gen")
					}
					assertNoPreviousCopies(t, paths)
				})
			}
		})
	}
}

// walFixture builds live data whose only conversation row exists solely in
// the WAL sidecar (the main DB file was copied before the row was written to
// the WAL), plus an archive of a newer generation. Restores start from the
// closed handle so the WAL is still on disk when the swap begins.
func walFixture(t *testing.T) (Paths, string) {
	t.Helper()
	paths := previousTestPaths(t)
	src := filepath.Join(t.TempDir(), "src.db")
	srcDB, err := sqlite.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Migrate(srcDB); err != nil {
		t.Fatal(err)
	}
	// Copy the main file first, then write the row that lives only in WAL.
	copyFile(t, src, paths.DB)
	if _, err := srcDB.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('c1', '', 'wal-gen', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	copyFile(t, src+"-wal", paths.DB+"-wal")
	if err := srcDB.Close(); err != nil {
		t.Fatal(err)
	}
	writePreviousTestFile(t, filepath.Join(paths.Artifacts, "marker.txt"), "old-artifact")
	writePreviousTestFile(t, filepath.Join(paths.Media, "marker.txt"), "old-media")

	// Archive from an unrelated service holding the new generation.
	other := previousTestPaths(t)
	osvc := NewService(other)
	odb, err := osvc.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer osvc.Close()
	if _, err := odb.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('c1', '', 'new-gen', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	writePreviousTestFile(t, filepath.Join(other.Artifacts, "marker.txt"), "new-artifact")
	writePreviousTestFile(t, filepath.Join(other.Media, "marker.txt"), "new-media")
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := osvc.Snapshot(odb, archive); err != nil {
		t.Fatal(err)
	}
	return paths, archive
}

func copyFile(t *testing.T, src, dst string) {
	t.Helper()
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Data that exists only in the WAL must survive a rolled-back restore: the
// WAL is part of the swap group, never deleted ahead of it. Every pre-commit
// swap step is failed in turn so the WAL rollback is covered from every point.
func TestRestoreRollbackKeepsDataOnlyInWAL(t *testing.T) {
	// Probe the step list on an identical fixture.
	probePaths, probeArchive := walFixture(t)
	probeSvc := NewService(probePaths)
	probeInj := &swapFailInjector{}
	probeSvc.swapStepHook = probeInj.hook
	if _, err := probeSvc.Restore(probeArchive); err != nil {
		t.Fatalf("probe restore: %v", err)
	}
	foundWAL := false
	for _, step := range probeInj.calls {
		if strings.Contains(step, "-wal") {
			foundWAL = true
		}
	}
	if !foundWAL {
		t.Fatalf("probe steps %v do not include a WAL step; WAL must be in the swap group", probeInj.calls)
	}
	commitIdx := journalCommitIndex(probeInj.calls)

	for i, step := range probeInj.calls {
		t.Run(step, func(t *testing.T) {
			paths, archive := walFixture(t)
			svc := NewService(paths)
			inj := &swapFailInjector{failAt: i + 1}
			svc.swapStepHook = inj.hook
			_, err := svc.Restore(archive)
			if commitIdx >= 0 && i > commitIdx {
				if err != nil {
					t.Fatalf("post-commit step %q failure = %v, want committed restore to succeed", step, err)
				}
				return
			}
			if !errors.Is(err, ErrSwapFailed) {
				t.Fatalf("restore error = %v, want ErrSwapFailed", err)
			}
			db := svc.DB()
			if db == nil {
				t.Fatal("service has no live handle after failed restore")
			}
			if got := previousTitle(t, db); got != "wal-gen" {
				t.Fatalf("live title = %q, want the WAL-only row %q (WAL lost during swap)", got, "wal-gen")
			}
			if _, err := db.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
				VALUES('c2', '', 'after-rollback', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
				t.Fatalf("write after failed restore: %v", err)
			}
			if got := rollbackReadMarker(t, filepath.Join(paths.Artifacts, "marker.txt")); got != "old-artifact" {
				t.Fatalf("artifacts marker = %q, want %q", got, "old-artifact")
			}
			assertNoPreviousCopies(t, paths)
		})
	}
}

// A damaged archive is rejected before the swap: distinct error, live handle
// and data untouched.
func TestRestoreValidationFailureIsNotSwapFailure(t *testing.T) {
	svc, paths, archive := setupRollbackFixture(t, rollbackFixtureOpts{})
	live := svc.DB()
	if err := os.WriteFile(archive, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Restore(archive)
	if !errors.Is(err, ErrInvalidArchive) {
		t.Fatalf("restore error = %v, want ErrInvalidArchive", err)
	}
	if errors.Is(err, ErrSwapFailed) {
		t.Fatalf("restore error = %v, validation failure must not look like a swap failure", err)
	}
	if svc.DB() != live {
		t.Fatal("validation failure disturbed the live handle")
	}
	if got := previousTitle(t, live); got != "old-gen" {
		t.Fatalf("live title = %q, want untouched %q", got, "old-gen")
	}
	assertNoPreviousCopies(t, paths)
}

// When rollback itself fails, the error says so and recovery copies remain
// on disk for startup recovery instead of being deleted. The journal stays so
// startup recovery knows which paths were mid-swap.
func TestRestoreRollbackFailureKeepsRecoveryCopies(t *testing.T) {
	steps := probeSwapSteps(t, rollbackFixtureOpts{})
	failAt := 0
	for i, step := range steps {
		if strings.HasPrefix(step, "install-") && strings.Contains(step, "artifacts") {
			failAt = i + 1 // last pre-commit artifacts step; cleanup steps are post-commit (#270)
		}
	}
	if failAt == 0 {
		t.Fatalf("probe steps %v have no artifacts step", steps)
	}
	svc, paths, archive := setupRollbackFixture(t, rollbackFixtureOpts{})
	inj := &swapFailInjector{failAt: failAt, failRollbackAt: 1}
	svc.swapStepHook = inj.hook
	_, err := svc.Restore(archive)
	if !errors.Is(err, ErrSwapFailed) || !errors.Is(err, ErrRollbackFailed) {
		t.Fatalf("restore error = %v, want ErrSwapFailed wrapping ErrRollbackFailed", err)
	}
	if !strings.Contains(err.Error(), "rollback") {
		t.Fatalf("restore error = %q, want it to mention the failed rollback", err)
	}
	if svc.DB() != nil {
		t.Fatal("live handle must stay closed when rollback fails")
	}
	// The journal must survive so startup recovery can settle the swap.
	journal := filepath.Join(filepath.Dir(paths.DB), "restore.journal.json")
	if _, err := os.Lstat(journal); err != nil {
		t.Fatalf("restore journal must survive a failed rollback: %v", err)
	}
	// Every path whose rollback step failed still has its ".previous" copy on
	// disk; the rollback stops at the first failure and continues with the
	// remaining pairs, so at least one recovery copy must remain.
	var remaining []string
	for _, live := range []string{paths.DB, paths.DB + "-wal", paths.DB + "-shm", paths.Artifacts, paths.Media} {
		if _, err := os.Lstat(live + ".previous"); err == nil {
			remaining = append(remaining, live+".previous")
		}
	}
	if len(remaining) == 0 {
		t.Fatal("no .previous recovery copy survived a failed rollback")
	}
	// The failed rollback step is the first pair in reverse order (media);
	// its .previous must be the one that remains.
	if _, err := os.Lstat(paths.Media + ".previous"); err != nil {
		t.Fatalf("media.previous (the pair whose rollback step failed) is missing: %v", err)
	}
}

// The restore guard vetoes the swap before the live handle is closed.
func TestRestoreGuardRefusesBeforeSwap(t *testing.T) {
	svc, paths, archive := setupRollbackFixture(t, rollbackFixtureOpts{})
	live := svc.DB()
	svc.SetRestoreGuard(func() error { return ErrRestoreWhileRunActive })
	_, err := svc.Restore(archive)
	if !errors.Is(err, ErrRestoreWhileRunActive) {
		t.Fatalf("restore error = %v, want ErrRestoreWhileRunActive", err)
	}
	if svc.DB() != live {
		t.Fatal("guard refusal disturbed the live handle")
	}
	if got := previousTitle(t, live); got != "old-gen" {
		t.Fatalf("live title = %q, want untouched %q", got, "old-gen")
	}
	assertNoPreviousCopies(t, paths)
}
