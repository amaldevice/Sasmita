package backup

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestHandleSnapshotAndRestoreMutualExclusion(t *testing.T) {
	dir := t.TempDir()
	svc := NewService(Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	})
	if _, err := svc.Open(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = svc.Close() })

	// Snapshot reserves the open handle, blocking Restore until it finishes.
	if err := svc.handle.beginSnapshot(); err != nil {
		t.Fatalf("beginSnapshot: %v", err)
	}
	if _, err := svc.Restore(filepath.Join(dir, "archive.tar.gz")); !errors.Is(err, ErrIllegalHandleTransition) {
		t.Fatalf("Restore during snapshot = %v, want ErrIllegalHandleTransition", err)
	}
	if got := svc.HandleState(); got != HandleOpen {
		t.Fatalf("handle state during blocked Restore = %s, want open", got)
	}
	svc.handle.endSnapshot()

	// Once the snapshot releases, Restore can enter restoring and Snapshot is refused.
	restoring, err := svc.handle.tryBeginRestore()
	if err != nil || !restoring {
		t.Fatalf("tryBeginRestore = (%v, %v), want (true, nil)", restoring, err)
	}
	if err := svc.handle.beginSnapshot(); !errors.Is(err, ErrHandleNotOpen) {
		t.Fatalf("beginSnapshot during restoring = %v, want ErrHandleNotOpen", err)
	}
	if err := svc.handle.transition(HandleOpen); err != nil {
		t.Fatalf("restore cleanup transition: %v", err)
	}
	// Closing preserves compatibility for callers passing an externally opened *sql.DB,
	// while still preventing Restore while that snapshot is active.
	if err := svc.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := svc.handle.beginSnapshot(); err != nil {
		t.Fatalf("beginSnapshot with external db while closed: %v", err)
	}
	if _, err := svc.Restore(filepath.Join(dir, "archive.tar.gz")); !errors.Is(err, ErrIllegalHandleTransition) {
		t.Fatalf("Restore during active external snapshot = %v, want ErrIllegalHandleTransition", err)
	}
	svc.handle.endSnapshot()
}
