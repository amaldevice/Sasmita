package backup

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
)

const (
	// AutoDirName keeps automatic snapshots separate from archives the user
	// chooses in Settings › Data. Only this directory is pruned.
	AutoDirName = "automatic-backups"
	// AutoPrefix and AutoSuffix identify an archive Sasmita wrote itself. A
	// user-made backup never matches both, even if it lives in AutoDirName.
	AutoPrefix = "auto-"
	AutoSuffix = ".tar.gz"
	// AutoKeep is how many recent automatic snapshots survive a startup.
	AutoKeep = 3
)

// OpenWithAutoSnapshot opens the live database, protects it with an automatic
// snapshot when migrations are pending, and only then migrates. A snapshot
// failure fails closed: no migration runs, so an upgrade never leaves data
// without a pre-migration copy.
func (s *Service) OpenWithAutoSnapshot() (*sql.DB, error) {
	// Recovery must run before the database is opened: sqlite.Open creates
	// an empty file when the live path is missing, which would hide a
	// stranded ".previous" copy of the user's data.
	if err := s.recoverAtStartup(); err != nil {
		return nil, err
	}
	db, err := s.openLive()
	if err != nil {
		return nil, err
	}
	pending, err := migrations.Pending(db)
	if err != nil {
		_ = s.closeLive()
		return nil, err
	}
	if pending {
		dest := filepath.Join(s.autoBackupsDir(),
			AutoPrefix+s.now().UTC().Format("20060102T150405.000000000")+AutoSuffix)
		if _, err := s.Snapshot(db, dest); err != nil {
			_ = s.closeLive()
			return nil, fmt.Errorf("automatic backup failed; migrations were not applied: %w", err)
		}
		if err := pruneAutomaticSnapshots(s.autoBackupsDir()); err != nil {
			_ = s.closeLive()
			return nil, err
		}
	}
	if err := s.migrator().Migrate(db); err != nil {
		_ = s.closeLive()
		return nil, err
	}
	return db, nil
}

// autoBackupsDir is the startup snapshot directory. The default keeps the
// historical layout; an explicit path lets the shell pass its resolved layout.
func (s *Service) autoBackupsDir() string {
	if s.Paths.AutomaticBackups != "" {
		return s.Paths.AutomaticBackups
	}
	return filepath.Join(filepath.Dir(s.Paths.DB), AutoDirName)
}

// pruneAutomaticSnapshots keeps the newest AutoKeep archives by name (the
// timestamp prefix sorts chronologically). Nothing else in the directory is
// touched, so user backups and session history are never deleted here.
func pruneAutomaticSnapshots(autoDir string) error {
	entries, err := os.ReadDir(autoDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var automatic []string
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(name, AutoPrefix) || !strings.HasSuffix(name, AutoSuffix) {
			continue
		}
		automatic = append(automatic, filepath.Join(autoDir, name))
	}
	sort.Strings(automatic)
	if len(automatic) <= AutoKeep {
		return nil
	}
	for _, path := range automatic[:len(automatic)-AutoKeep] {
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return nil
}
