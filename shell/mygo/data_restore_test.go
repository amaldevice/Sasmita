package main

import (
	"errors"
	"fmt"
	"testing"

	"github.com/amaldevice/sasmita/internal/backup"
)

// A failed swap closes the live handle (and rolls the data back), so the
// shell must rebuild its service graph exactly as after a successful
// restore; a refused archive leaves everything untouched and must not
// trigger a rebuild.
func TestHandleRestoreErrorRebuildsOnlyAfterSwapFailure(t *testing.T) {
	rebuilt := 0
	previous := runSetup
	runSetup = func(s *shellService) error {
		rebuilt++
		s.data = backup.NewService(backup.Paths{DB: "rebuilt.db"})
		return nil
	}
	t.Cleanup(func() { runSetup = previous })

	shell := &shellService{}
	swapErr := fmt.Errorf("%w: swap step install-db: boom", backup.ErrSwapFailed)
	if got := shell.handleRestoreError(swapErr); !errors.Is(got, backup.ErrSwapFailed) {
		t.Fatalf("handleRestoreError(swap) = %v, want the swap error propagated", got)
	}
	if rebuilt != 1 || shell.data == nil {
		t.Fatalf("swap failure did not rebuild the service graph (rebuilds = %d)", rebuilt)
	}

	rebuilt = 0
	if got := shell.handleRestoreError(backup.ErrInvalidArchive); !errors.Is(got, backup.ErrInvalidArchive) {
		t.Fatalf("handleRestoreError(invalid) = %v, want ErrInvalidArchive propagated", got)
	}
	if rebuilt != 0 {
		t.Fatalf("validation failure triggered %d rebuilds, want none", rebuilt)
	}
}

// When the rollback also failed, the error still propagates as a swap
// failure after the rebuild attempt.
func TestHandleRestoreErrorKeepsSwapErrorWhenRebuildFails(t *testing.T) {
	previous := runSetup
	runSetup = func(s *shellService) error { return errors.New("setup boom") }
	t.Cleanup(func() { runSetup = previous })

	shell := &shellService{}
	rollbackErr := fmt.Errorf("%w: %w: rollback failed", backup.ErrSwapFailed, backup.ErrRollbackFailed)
	got := shell.handleRestoreError(rollbackErr)
	if !errors.Is(got, backup.ErrSwapFailed) || !errors.Is(got, backup.ErrRollbackFailed) {
		t.Fatalf("handleRestoreError(rollback) = %v, want swap+rollback markers preserved", got)
	}
}
