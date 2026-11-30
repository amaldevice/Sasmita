package paths

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// migrateLegacy snapshots the legacy data, copies it into the new home and
// writes the marker last. The legacy directory is never deleted: it stays as a
// manual fallback even after a successful migration.
func migrateLegacy(legacy, home string) error {
	marker := filepath.Join(home, Marker)
	if _, err := os.Lstat(marker); err == nil {
		return fmt.Errorf("%s already exists; refusing to migrate %s", marker, legacy)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	// Work on a copy first. A failed backup must not mkdir in the new home,
	// touch the legacy files or leave a half-finished data set behind.
	staging, err := os.MkdirTemp("", "sasmita-migration-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(staging)

	staged := dataPaths(staging)
	if err := copyTree(staging, legacy); err != nil {
		return fmt.Errorf("stage legacy data: %w", err)
	}
	if exists(staged.DB) {
		if err := writeMigrationBackup(staged, staging); err != nil {
			return err
		}
	}

	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if exists(filepath.Join(staging, "pre-migration.tar.gz")) {
		if err := installMigrationBackup(staging, home); err != nil {
			return err
		}
	}
	if err := copyTree(home, legacy); err != nil {
		return fmt.Errorf("copy legacy data: %w", err)
	}

	file, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("write migration marker: %w", err)
	}
	stamp := time.Now().UTC().Format(time.RFC3339Nano) + "\n"
	_, writeErr := io.WriteString(file, stamp)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func dataPaths(dir string) backup.Paths {
	return backup.Paths{
		DB:        filepath.Join(dir, "sasmita.db"),
		Artifacts: filepath.Join(dir, "artifacts"),
		Media:     filepath.Join(dir, "media"),
	}
}

// writeMigrationBackup uses the same snapshot service as startup and Settings,
// so the pre-migration copy is a restorable archive rather than a raw file copy.
func writeMigrationBackup(staged backup.Paths, dir string) error {
	db, err := sqlite.Open(staged.DB)
	if err != nil {
		return fmt.Errorf("open legacy database for backup: %w", err)
	}
	defer db.Close()
	if _, err := backup.NewService(staged).Snapshot(db, filepath.Join(dir, "pre-migration.tar.gz")); err != nil {
		return fmt.Errorf("legacy backup failed; nothing was migrated: %w", err)
	}
	return nil
}

// installMigrationBackup moves the completed archive into the new home. The
// copy is staged under a temp name so a partial write is never seen as a backup.
func installMigrationBackup(staging, home string) error {
	autoDir := filepath.Join(home, backup.AutoDirName)
	if err := os.MkdirAll(autoDir, 0o700); err != nil {
		return err
	}
	name := backup.AutoPrefix + "migration-" + time.Now().UTC().Format("20060102T150405.000000000") + backup.AutoSuffix
	dst := filepath.Join(autoDir, name)
	tmp := dst + ".tmp"

	src, err := os.Open(filepath.Join(staging, "pre-migration.tar.gz"))
	if err != nil {
		return err
	}
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		_ = src.Close()
		return err
	}
	_, copyErr := io.Copy(out, src)
	srcErr := src.Close()
	closeErr := out.Close()
	if copyErr != nil || srcErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return copyErr
		}
		if srcErr != nil {
			return srcErr
		}
		return closeErr
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

// copyTree copies regular files only. An existing destination that is equally
// new or newer wins: a racing process may already have written fresher data.
func copyTree(dstRoot, srcRoot string) error {
	if _, err := os.Lstat(srcRoot); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	return filepath.WalkDir(srcRoot, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcRoot, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dstRoot, rel)
		if entry.IsDir() {
			return os.MkdirAll(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		srcInfo, err := entry.Info()
		if err != nil {
			return err
		}
		if dstInfo, err := os.Lstat(target); err == nil {
			if dstInfo.IsDir() {
				return fmt.Errorf("migration target %s is a directory", target)
			}
			if !srcInfo.ModTime().After(dstInfo.ModTime()) {
				return nil
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return copyFile(path, target, srcInfo.ModTime())
	})
}

func copyFile(src, dst string, modTime time.Time) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	tmp := dst + ".sasmita-migrate-tmp"
	out, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		_ = in.Close()
		return err
	}
	_, copyErr := io.Copy(out, in)
	srcErr := in.Close()
	closeErr := out.Close()
	if copyErr != nil || srcErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if copyErr != nil {
			return copyErr
		}
		if srcErr != nil {
			return srcErr
		}
		return closeErr
	}
	if err := os.Chtimes(tmp, modTime, modTime); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
