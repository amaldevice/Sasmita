package desktop

import (
	"context"
	"errors"
	"os"

	"github.com/amaldevice/sasmita/internal/backup"
)

// ErrNoBackup means the shell has not wired a backup service yet.
var ErrNoBackup = errors.New("backup is not configured")

// DataUsageDTO is the space shown by Settings › Data. Bytes are plain integers;
// the renderer decides how to format them for the selected locale.
type DataUsageDTO struct {
	HistoryBytes   int64 `json:"historyBytes"`
	ArtifactsBytes int64 `json:"artifactsBytes"`
	MediaBytes     int64 `json:"mediaBytes"`
	TotalBytes     int64 `json:"totalBytes"`
}

// BackupResultDTO reports the written archive and the data it contains.
type BackupResultDTO struct {
	Path          string        `json:"path"`
	Bytes         int64         `json:"bytes"`
	SchemaVersion int           `json:"schemaVersion"`
	Counts        backup.Counts `json:"counts"`
}

// RestoreResultDTO reports the archive that became the live data directory.
type RestoreResultDTO struct {
	Path          string        `json:"path"`
	SchemaVersion int           `json:"schemaVersion"`
	Counts        backup.Counts `json:"counts"`
}

// SetBackup wires the app-owned backup service into the bindings adapter.
// When an application service is present it also installs the restore guard:
// a restore closes the live database handle, so it is refused while a run
// could still do work instead of stranding that run on a closed handle.
func (s *Service) SetBackup(service *backup.Service) {
	s.backup = service
	if service == nil || s.svc == nil {
		return
	}
	svc := s.svc
	service.SetRestoreGuard(func() error {
		active, err := svc.HasExecutingRuns(context.Background())
		if err != nil {
			return err
		}
		if active {
			return backup.ErrRestoreWhileRunActive
		}
		return nil
	})
}

func (s *Service) GetDataUsage(ctx context.Context) (DataUsageDTO, error) {
	if s.backup == nil {
		return DataUsageDTO{}, ErrNoBackup
	}
	usage, err := s.backup.Usage()
	if err != nil {
		return DataUsageDTO{}, err
	}
	return DataUsageDTO{
		HistoryBytes:   usage.HistoryBytes,
		ArtifactsBytes: usage.ArtifactsBytes,
		MediaBytes:     usage.MediaBytes,
		TotalBytes:     usage.TotalBytes,
	}, nil
}

func (s *Service) BackupData(ctx context.Context, path string) (BackupResultDTO, error) {
	if s.backup == nil || s.backup.DB() == nil {
		return BackupResultDTO{}, ErrNoBackup
	}
	manifest, err := s.backup.Snapshot(s.backup.DB(), path)
	if err != nil {
		return BackupResultDTO{}, err
	}
	var bytes int64
	if info, statErr := os.Stat(path); statErr == nil {
		bytes = info.Size()
	}
	return BackupResultDTO{
		Path: path, Bytes: bytes,
		SchemaVersion: manifest.SchemaVersion, Counts: manifest.Counts,
	}, nil
}

func (s *Service) RestoreData(ctx context.Context, path string) (RestoreResultDTO, error) {
	if s.backup == nil {
		return RestoreResultDTO{}, ErrNoBackup
	}
	manifest, err := s.backup.Restore(path)
	if err != nil {
		return RestoreResultDTO{}, err
	}
	return RestoreResultDTO{
		Path:          path,
		SchemaVersion: manifest.SchemaVersion, Counts: manifest.Counts,
	}, nil
}
