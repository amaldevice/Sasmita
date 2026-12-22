package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/egoist/mygo"
)

// runSetup rebuilds the whole service graph. It is a seam so tests can prove
// the rebuild happens without standing up the full shell.
var runSetup = setup

var backupFilters = []mygo.FileFilter{{Name: "Sasmita backup", Extensions: []string{"tar.gz"}}}

// GetDataUsage reports the bytes held by canonical history, artifacts and media.
func (s *shellService) GetDataUsage(ctx context.Context) (desktop.DataUsageDTO, error) {
	return s.bindings.GetDataUsage(ctx)
}

// BackupData asks for a destination, then writes one self-contained archive.
// An empty path means the dialog was cancelled, not a failed backup.
func (s *shellService) BackupData(ctx context.Context) (desktop.BackupResultDTO, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		home = ""
	}
	name := "sasmita-backup-" + time.Now().Format("20060102-1504") + ".tar.gz"
	path, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "Save Sasmita backup",
		DefaultPath: filepath.Join(home, name), Filters: backupFilters,
	})
	if err != nil {
		return desktop.BackupResultDTO{}, err
	}
	if path == "" {
		return desktop.BackupResultDTO{}, nil
	}
	return s.bindings.BackupData(ctx, path)
}

// RestoreData asks for an archive and restores it. A successful swap replaces
// every service built in setup, so the service graph is rebuilt here; the
// renderer reloads its own view of canonical history afterwards. A swap that
// fails partway closes the live handle too (the backup service rolls the data
// back and reopens its own handle), so the graph is rebuilt there as well —
// services holding the pre-swap *sql.DB must not survive either outcome. A
// refused archive never touched the handle and needs no rebuild.
func (s *shellService) RestoreData(ctx context.Context) (desktop.RestoreResultDTO, error) {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "Restore Sasmita backup", Filters: backupFilters,
	})
	if err != nil {
		return desktop.RestoreResultDTO{}, err
	}
	if len(paths) == 0 || paths[0] == "" {
		return desktop.RestoreResultDTO{}, nil
	}
	result, err := s.bindings.RestoreData(ctx, paths[0])
	if err != nil {
		return desktop.RestoreResultDTO{}, s.handleRestoreError(err)
	}
	if err := s.rebuildAfterRestore(); err != nil {
		return desktop.RestoreResultDTO{}, err
	}
	return result, nil
}

// rebuildAfterRestore drops the pre-swap service graph and builds a fresh
// one over whatever generation is now live.
func (s *shellService) rebuildAfterRestore() error {
	if s.data != nil {
		_ = s.data.Close()
	}
	shutdownMCP(s)
	return runSetup(s)
}

// handleRestoreError rebuilds the service graph when the restore reached the
// file swap (ErrSwapFailed, including a failed rollback), then returns the
// original error so the UI can tell a swap failure from a damaged archive.
// Validation failures leave the live handle untouched and skip the rebuild.
func (s *shellService) handleRestoreError(err error) error {
	if !errors.Is(err, backup.ErrSwapFailed) {
		return err
	}
	if rebuildErr := s.rebuildAfterRestore(); rebuildErr != nil {
		return fmt.Errorf("%w (rebuilding services after the failed restore also failed: %v)", err, rebuildErr)
	}
	return err
}
