package paths

import (
	"archive/tar"
	"compress/gzip"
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
	// Back up whatever exists in the legacy home, even a config-only install
	// with no database. A failed backup must abort before anything is copied.
	if err := writeMigrationBackup(staged, staging, staging); err != nil {
		return err
	}

	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := installMigrationBackup(staging, home); err != nil {
		return err
	}
	// config.json is not part of backup.Service's snapshot; keep a plain copy
	// beside the archive so the old seed configuration is recoverable too.
	if cfg := filepath.Join(staging, "config.json"); exists(cfg) {
		dst := filepath.Join(home, backup.AutoDirName, "pre-migration-config.json")
		if err := copyFile(cfg, dst, time.Now().UTC()); err != nil {
			return fmt.Errorf("back up legacy config: %w", err)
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
func writeMigrationBackup(staged backup.Paths, dir, stagedRoot string) error {
	dest := filepath.Join(dir, "pre-migration.tar.gz")
	if exists(staged.DB) {
		db, err := sqlite.Open(staged.DB)
		if err != nil {
			return fmt.Errorf("open legacy database for backup: %w", err)
		}
		defer db.Close()
		if _, err := backup.NewService(staged).Snapshot(db, dest); err != nil {
			return fmt.Errorf("legacy backup failed; nothing was migrated: %w", err)
		}
		return nil
	}
	// No database: archive the rest of the legacy home instead of silently
	// migrating without a safety copy.
	if err := archiveTree(stagedRoot, dest); err != nil {
		return fmt.Errorf("legacy backup failed; nothing was migrated: %w", err)
	}
	return nil
}

// archiveTree writes a plain tar.gz of a staged directory. It is the fallback
// for legacy installs that have configuration but no database yet.
func archiveTree(root, dest string) error {
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(out)
	tw := tar.NewWriter(gz)
	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		header, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		header.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(header); err != nil {
			return err
		}
		file, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, file)
		closeErr := file.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	twErr := tw.Close()
	gzErr := gz.Close()
	outErr := out.Close()
	if walkErr != nil {
		return walkErr
	}
	if twErr != nil {
		return twErr
	}
	if gzErr != nil {
		return gzErr
	}
	return outErr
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
