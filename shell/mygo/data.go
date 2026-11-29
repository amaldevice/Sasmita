package main

import (
	"context"
	"os"
	"path/filepath"
	"time"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/egoist/mygo"
)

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
// renderer reloads its own view of canonical history afterwards.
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
		return desktop.RestoreResultDTO{}, err
	}
	if s.data != nil {
		_ = s.data.Close()
	}
	shutdownMCP(s)
	if err := setup(s); err != nil {
		return desktop.RestoreResultDTO{}, err
	}
	return result, nil
}
