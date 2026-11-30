package backup_test

import (
	"database/sql"
	"errors"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
)

// The live handle has four explicit states. Only these edges are legal; a
// snapshot may not run while a restore is validating or swapping files.
func TestBackupHandleStateTransitionsAreGuarded(t *testing.T) {
	for _, tc := range []struct {
		from, to backup.HandleState
		want     bool
	}{
		{backup.HandleClosed, backup.HandleOpen, true},
		{backup.HandleOpen, backup.HandleClosed, true},
		{backup.HandleOpen, backup.HandleRestoring, true},
		{backup.HandleRestoring, backup.HandleOpen, true},
		{backup.HandleRestoring, backup.HandleClosed, true},
		{backup.HandleClosed, backup.HandleSwapping, true},
		{backup.HandleSwapping, backup.HandleOpen, true},
		{backup.HandleSwapping, backup.HandleClosed, true},
		{backup.HandleClosed, backup.HandleRestoring, false},
		{backup.HandleOpen, backup.HandleSwapping, false},
		{backup.HandleRestoring, backup.HandleSwapping, false},
		{backup.HandleOpen, backup.HandleOpen, false},
		{backup.HandleSwapping, backup.HandleRestoring, false},
	} {
		if got := tc.from.CanTransitionTo(tc.to); got != tc.want {
			t.Errorf("%s -> %s = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func newHandleService(t *testing.T) (*backup.Service, backup.Paths) {
	t.Helper()
	dir := t.TempDir()
	paths := backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
	svc := backup.NewService(paths)
	db, err := svc.Open()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO conversations(id, project_id, title, created_at, updated_at)
		VALUES('c1', '', 'before', '2026-11-30T09:00:00Z', '2026-11-30T09:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	return svc, paths
}

func liveTitle(t *testing.T, db *sql.DB) string {
	t.Helper()
	var title string
	if err := db.QueryRow(`SELECT title FROM conversations WHERE id = 'c1'`).Scan(&title); err != nil {
		t.Fatalf("read live title: %v", err)
	}
	return title
}

// A refused archive never reaches the swap: the live handle stays open and
// points at the same, untouched database.
func TestFailedRestoreKeepsLiveHandleOpen(t *testing.T) {
	svc, _ := newHandleService(t)
	live := svc.DB()
	if svc.HandleState() != backup.HandleOpen {
		t.Fatalf("state = %s, want open", svc.HandleState())
	}
	archive := filepath.Join(t.TempDir(), "broken.tar.gz")
	if err := os.WriteFile(archive, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(archive); !errors.Is(err, backup.ErrInvalidArchive) {
		t.Fatalf("restore error = %v, want ErrInvalidArchive", err)
	}
	if svc.HandleState() != backup.HandleOpen {
		t.Fatalf("state after refused restore = %s, want open", svc.HandleState())
	}
	if svc.DB() != live {
		t.Fatal("failed restore swapped the live handle")
	}
	if got := liveTitle(t, live); got != "before" {
		t.Fatalf("live title = %q, want before", got)
	}
}

// A successful restore closes the stale handle, swaps files and reopens a new
// handle; callers holding the old handle must not be able to keep using it.
func TestRestoreSwapsAndReopensHandle(t *testing.T) {
	svc, _ := newHandleService(t)
	old := svc.DB()
	archive := filepath.Join(t.TempDir(), "valid.tar.gz")
	if _, err := svc.Snapshot(old, archive); err != nil {
		t.Fatal(err)
	}
	if _, err := old.Exec(`UPDATE conversations SET title = 'after' WHERE id = 'c1'`); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Restore(archive); err != nil {
		t.Fatal(err)
	}
	if svc.HandleState() != backup.HandleOpen {
		t.Fatalf("state = %s, want open", svc.HandleState())
	}
	fresh := svc.DB()
	if fresh == nil || fresh == old {
		t.Fatal("restore did not install a new live handle")
	}
	if got := liveTitle(t, fresh); got != "before" {
		t.Fatalf("restored title = %q, want before", got)
	}
	var probe int
	if err := old.QueryRow(`SELECT 1`).Scan(&probe); err == nil {
		t.Fatal("the stale handle is still usable after the swap")
	}
}

// Close from the restoring state is illegal: the validation phase must leave
// the live database available until every archive check has passed.
func TestCloseIsRefusedWhileRestoreValidates(t *testing.T) {
	svc, _ := newHandleService(t)
	archive := filepath.Join(t.TempDir(), "valid.tar.gz")
	if _, err := svc.Snapshot(svc.DB(), archive); err != nil {
		t.Fatal(err)
	}
	var closeErr error
	svc.SetMigrator(recordingMigrator(func(db *sql.DB) error {
		closeErr = svc.Close()
		return migrations.Migrate(db)
	}))
	if _, err := svc.Restore(archive); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(closeErr, backup.ErrIllegalHandleTransition) {
		t.Fatalf("close during restore = %v, want ErrIllegalHandleTransition", closeErr)
	}
	if svc.HandleState() != backup.HandleOpen {
		t.Fatalf("state = %s, want open", svc.HandleState())
	}
}

// Property-style check over restore sequences: a failed restore preserves the
// current handle, a successful one installs a fresh handle, and the service is
// never left in a non-open state after either outcome.
func TestBackupHandleSequenceInvariants(t *testing.T) {
	for seed := int64(0); seed < 4; seed++ {
		rng := rand.New(rand.NewSource(seed))
		svc, _ := newHandleService(t)
		dir := t.TempDir()
		valid := filepath.Join(dir, "valid.tar.gz")
		if _, err := svc.Snapshot(svc.DB(), valid); err != nil {
			t.Fatal(err)
		}
		broken := filepath.Join(dir, "broken.tar.gz")
		if err := os.WriteFile(broken, []byte("bad"), 0o600); err != nil {
			t.Fatal(err)
		}
		current := svc.DB()
		for step := 0; step < 6; step++ {
			switch rng.Intn(3) {
			case 0:
				if _, err := svc.Snapshot(svc.DB(), filepath.Join(dir, "again.tar.gz")); err != nil {
					t.Fatalf("seed %d step %d snapshot: %v", seed, step, err)
				}
			case 1:
				if _, err := svc.Restore(broken); !errors.Is(err, backup.ErrInvalidArchive) {
					t.Fatalf("seed %d step %d failed restore = %v", seed, step, err)
				}
				if svc.HandleState() != backup.HandleOpen || svc.DB() != current {
					t.Fatalf("seed %d step %d: failed restore disturbed the handle", seed, step)
				}
			case 2:
				if _, err := svc.Restore(valid); err != nil {
					t.Fatalf("seed %d step %d restore: %v", seed, step, err)
				}
				if svc.HandleState() != backup.HandleOpen || svc.DB() == current {
					t.Fatalf("seed %d step %d: successful restore did not swap the handle", seed, step)
				}
				current = svc.DB()
			}
		}
	}
}
