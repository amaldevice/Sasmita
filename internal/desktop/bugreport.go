package desktop

import (
	"context"
	"runtime"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
)

// BugReportDTO is the safe diagnostics payload attached to an in-app bug
// report (#176). It carries only aggregates — app and schema versions,
// OS/arch, byte totals, row counts and the usage aggregates — never API keys,
// base URLs, headers, local paths, or chat/report content.
type BugReportDTO struct {
	AppVersion     string         `json:"appVersion"`
	SchemaVersion  int            `json:"schemaVersion"`
	OS             string         `json:"os"`
	Arch           string         `json:"arch"`
	HistoryBytes   int64          `json:"historyBytes"`
	ArtifactsBytes int64          `json:"artifactsBytes"`
	MediaBytes     int64          `json:"mediaBytes"`
	TotalBytes     int64          `json:"totalBytes"`
	Counts         backup.Counts  `json:"counts"`
	Usage          UsageReportDTO `json:"usage"`
}

// GetBugReport composes the safe diagnostics payload for the in-app dialog.
// Missing pieces degrade to zero values instead of failing: a bug report must
// stay filable precisely when part of the app is broken.
func (s *Service) GetBugReport(ctx context.Context) (BugReportDTO, error) {
	report := BugReportDTO{
		AppVersion:    backup.BuildVersion,
		SchemaVersion: migrations.Latest,
		OS:            runtime.GOOS,
		Arch:          runtime.GOARCH,
	}
	if s.backup != nil {
		if usage, err := s.backup.Usage(); err == nil {
			report.HistoryBytes = usage.HistoryBytes
			report.ArtifactsBytes = usage.ArtifactsBytes
			report.MediaBytes = usage.MediaBytes
			report.TotalBytes = usage.TotalBytes
		}
		report.Counts = s.backup.Counts()
	}
	if usage, err := s.GetUsageReport(ctx); err == nil {
		report.Usage = usage
	}
	return report, nil
}
