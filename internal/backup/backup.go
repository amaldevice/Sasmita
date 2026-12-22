// Package backup writes one self-contained archive of the app's data and
// restores it into a fresh directory. SQLite is copied with VACUUM INTO so the
// snapshot is consistent without stopping a run; artifact and media bytes live
// beside the database and are packed with a checksummed manifest (TAD §13).
package backup

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

const (
	// Format is the archive contract. Restore refuses any other format.
	Format = "sasmita-backup/1"
	// ManifestName, DBName, ArtifactsName and MediaName are archive-relative
	// names. Nothing outside these four entries is written to an archive.
	ManifestName  = "manifest.json"
	DBName        = "sasmita.db"
	ArtifactsName = "artifacts"
	MediaName     = "media"

	// maxArchiveBytes bounds decompression so a damaged archive cannot exhaust
	// the machine (TAD §20 output bombs).
	maxArchiveBytes = 8 << 30
)

// BuildVersion is overridden at link time with -X. It records which app build
// wrote an archive, not whether an older build can still restore it.
var BuildVersion = "dev"

// ErrInvalidArchive is the plain failure returned for a damaged, foreign or
// tampered archive. Callers map it to one short user-facing message.
var ErrInvalidArchive = errors.New("backup file is damaged or not a Sasmita backup")

// ErrPreviousRecoveryFailed reports that a stranded ".previous" copy could not
// be moved back into place at startup. Startup stops instead of opening a
// fresh database underneath it.
var ErrPreviousRecoveryFailed = errors.New("failed to recover .previous data copy")

// Paths locates the three pieces of app data. DB lives in the data directory;
// artifacts and media are siblings so one directory swap replaces all three.
// AutomaticBackups optionally names the startup snapshot directory; when empty
// it defaults to <dir(DB)>/automatic-backups.
type Paths struct {
	DB               string
	Artifacts        string
	Media            string
	AutomaticBackups string
}

// Counts is recorded in the manifest and rechecked against the restored DB.
type Counts struct {
	Conversations int `json:"conversations"`
	Approvals     int `json:"approvals"`
	Artifacts     int `json:"artifacts"`
	Media         int `json:"media"`
}

// Manifest is the archive's own description. Files maps archive-relative paths
// to hex SHA-256; the manifest itself is the only file not listed.
type Manifest struct {
	Format        string            `json:"format"`
	SchemaVersion int               `json:"schemaVersion"`
	AppVersion    string            `json:"appVersion"`
	CreatedAt     string            `json:"createdAt"`
	Counts        Counts            `json:"counts"`
	Files         map[string]string `json:"files"`
}

// Usage is the space shown by Settings › Data. History is the database plus
// its WAL; artifacts and media are the two content-addressed directories.
type Usage struct {
	HistoryBytes   int64 `json:"historyBytes"`
	ArtifactsBytes int64 `json:"artifactsBytes"`
	MediaBytes     int64 `json:"mediaBytes"`
	TotalBytes     int64 `json:"totalBytes"`
}

// Migrator is the forward-migration seam. Production uses migrations.Migrate;
// a test injects a later migration to prove restore runs it before the swap.
type Migrator interface {
	Migrate(*sql.DB) error
}

type migratorFunc func(*sql.DB) error

func (f migratorFunc) Migrate(db *sql.DB) error { return f(db) }

// Service owns the live handle and the data paths. Snapshot never closes it;
// Restore closes it only after the archive has been fully validated, and every
// open/close/swap edge goes through the guarded handle state machine.
type Service struct {
	Paths      Paths
	Migrator   Migrator
	AppVersion string
	Now        func() time.Time

	handle *handleState
	liveMu sync.RWMutex
	live   *sql.DB

	// renamePrevious moves a recovered ".previous" copy into place. Nil means
	// os.Rename; tests inject a failure here instead of relying on folder
	// permissions, which do not fail the same way when running as root.
	renamePrevious func(oldpath, newpath string) error
}

func (s *Service) renameRecovered(oldpath, newpath string) error {
	if s.renamePrevious != nil {
		return s.renamePrevious(oldpath, newpath)
	}
	return os.Rename(oldpath, newpath)
}

func NewService(paths Paths) *Service {
	return &Service{
		Paths:      paths,
		Migrator:   migratorFunc(migrations.Migrate),
		AppVersion: BuildVersion,
		Now:        time.Now,
		handle:     newHandleState(),
	}
}

// SetMigrator overrides the forward-migration seam, e.g. to stand in for a
// later migration in a backup/restore seam test.
func (s *Service) SetMigrator(m Migrator) { s.Migrator = m }

func (s *Service) migrator() Migrator {
	if s.Migrator != nil {
		return s.Migrator
	}
	return migratorFunc(migrations.Migrate)
}

func (s *Service) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

// recoverPrevious restores a stranded ".previous" copy for every data path
// whose live copy is missing. A restore interrupted between renaming the live
// path aside and installing the staged one leaves the database only under
// ".previous"; opening the live path then would create an empty database and
// hide the user's data. When the live path exists it stays authoritative and
// its ".previous" sibling is left untouched for later cleanup decisions.
//
// An empty live directory counts as missing: paths.Ensure creates artifacts
// and media empty before startup ever opens the database. Without a journal
// this cannot tell which generation each path belongs to; it only recovers
// paths that are gone.
func (s *Service) recoverPrevious() error {
	candidates := []string{
		s.Paths.DB,
		s.Paths.DB + "-wal",
		s.Paths.DB + "-shm",
		s.Paths.Artifacts,
		s.Paths.Media,
	}
	for _, live := range candidates {
		previous := live + ".previous"
		if _, err := os.Lstat(previous); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return fmt.Errorf("%w: stat %s: %w", ErrPreviousRecoveryFailed, previous, err)
		}
		liveInfo, err := os.Lstat(live)
		switch {
		case err == nil:
			if !liveInfo.IsDir() {
				continue
			}
			empty, err := dirIsEmpty(live)
			if err != nil {
				return fmt.Errorf("%w: stat %s: %w", ErrPreviousRecoveryFailed, live, err)
			}
			if !empty {
				continue
			}
			if err := os.Remove(live); err != nil {
				return fmt.Errorf("%w: remove empty %s: %w", ErrPreviousRecoveryFailed, live, err)
			}
		case errors.Is(err, os.ErrNotExist):
		default:
			return fmt.Errorf("%w: stat %s: %w", ErrPreviousRecoveryFailed, live, err)
		}
		if err := s.renameRecovered(previous, live); err != nil {
			return fmt.Errorf("%w: restore %s to %s: %w", ErrPreviousRecoveryFailed, previous, live, err)
		}
	}
	return nil
}

func dirIsEmpty(path string) (bool, error) {
	entries, err := os.ReadDir(path)
	if err != nil {
		return false, err
	}
	return len(entries) == 0, nil
}

// Open opens the live database and brings it up to the current schema.
func (s *Service) Open() (*sql.DB, error) {
	if err := s.recoverPrevious(); err != nil {
		return nil, err
	}
	db, err := s.openLive()
	if err != nil {
		return nil, err
	}
	if err := s.migrator().Migrate(db); err != nil {
		_ = s.closeLive()
		return nil, err
	}
	return db, nil
}

// openLive opens without migrating: a restored copy was already migrated in
// its staging directory, so running the migrator twice would replay it.
// Only a closed handle (startup) or a finished swap may open the live file.
func (s *Service) openLive() (*sql.DB, error) {
	state := s.handle.current()
	if state != HandleClosed && state != HandleSwapping {
		return nil, fmt.Errorf("%w: cannot open from %s", ErrIllegalHandleTransition, state)
	}
	db, err := sqlite.Open(s.Paths.DB)
	if err != nil {
		return nil, err
	}
	if err := s.handle.transition(HandleOpen); err != nil {
		_ = db.Close()
		return nil, err
	}
	s.liveMu.Lock()
	s.live = db
	s.liveMu.Unlock()
	return db, nil
}

// DB is the handle Snapshot reads from. It is nil until Open is called.
func (s *Service) DB() *sql.DB {
	s.liveMu.RLock()
	defer s.liveMu.RUnlock()
	return s.live
}

// HandleState reports the current lifecycle state of the live handle.
func (s *Service) HandleState() HandleState { return s.handle.current() }

// closeLive closes the handle and clears the pointer in one guarded step. The
// restoring state is allowed here because Restore uses it for the validated
// close just before the file swap; callers outside Restore cannot close midway.
func (s *Service) closeLive() error {
	state := s.handle.current()
	if state != HandleOpen && state != HandleRestoring {
		return fmt.Errorf("%w: cannot close from %s", ErrIllegalHandleTransition, state)
	}
	if err := s.handle.transition(HandleClosed); err != nil {
		return err
	}
	s.liveMu.Lock()
	db := s.live
	s.live = nil
	s.liveMu.Unlock()
	if db == nil {
		return nil
	}
	return db.Close()
}

// Close releases the live handle before a file swap. It is refused while a
// restore owns the files: only the restore's own validated close may proceed.
func (s *Service) Close() error {
	state := s.handle.current()
	if state == HandleClosed {
		return nil
	}
	if state != HandleOpen {
		return fmt.Errorf("%w: cannot close from %s", ErrIllegalHandleTransition, state)
	}
	return s.closeLive()
}

// Snapshot writes a consistent, checksummed archive to dest. VACUUM INTO runs
// on the live handle outside any transaction (modernc sqlite uses one conn).
func (s *Service) Snapshot(db *sql.DB, dest string) (Manifest, error) {
	if db == nil {
		return Manifest{}, errors.New("database is not open")
	}
	if err := s.handle.beginSnapshot(); err != nil {
		return Manifest{}, err
	}
	defer s.handle.endSnapshot()
	if dest == "" {
		return Manifest{}, errors.New("backup path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
		return Manifest{}, err
	}
	staging, err := os.MkdirTemp(filepath.Dir(dest), ".sasmita-snapshot-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(staging)

	if _, err := db.Exec("VACUUM INTO ?", filepath.Join(staging, DBName)); err != nil {
		return Manifest{}, fmt.Errorf("copy database: %w", err)
	}
	if err := copyTree(filepath.Join(staging, ArtifactsName), s.Paths.Artifacts); err != nil {
		return Manifest{}, err
	}
	if err := copyTree(filepath.Join(staging, MediaName), s.Paths.Media); err != nil {
		return Manifest{}, err
	}
	version, err := migrations.Version(db)
	if err != nil {
		return Manifest{}, err
	}
	counts, err := countRows(db)
	if err != nil {
		return Manifest{}, err
	}
	files, err := checksumTree(staging)
	if err != nil {
		return Manifest{}, err
	}
	appVersion := s.AppVersion
	if appVersion == "" {
		appVersion = BuildVersion
	}
	manifest := Manifest{
		Format:        Format,
		SchemaVersion: version,
		AppVersion:    appVersion,
		CreatedAt:     s.now().UTC().Format(time.RFC3339Nano),
		Counts:        counts,
		Files:         files,
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return Manifest{}, err
	}
	if err := os.WriteFile(filepath.Join(staging, ManifestName), raw, 0o600); err != nil {
		return Manifest{}, err
	}
	if err := pack(staging, dest); err != nil {
		return Manifest{}, err
	}
	return manifest, nil
}

// Restore validates the archive before touching live data, migrates the
// extracted copy forward, closes the live handle and swaps each path in with
// an atomic rename. On any validation failure it returns ErrInvalidArchive and
// leaves the current data directory untouched.
func (s *Service) Restore(archive string) (Manifest, error) {
	if archive == "" {
		return Manifest{}, errors.New("backup path is empty")
	}
	// While validating, the live handle must stay open: a refused archive
	// leaves the current data directory untouched. The deferred reset covers
	// every validation error path below.
	restoring, err := s.handle.tryBeginRestore()
	if err != nil {
		return Manifest{}, err
	}
	if restoring {
		defer func() {
			if s.handle.current() == HandleRestoring {
				_ = s.handle.transition(HandleOpen)
			}
		}()
	}
	dir := filepath.Dir(s.Paths.DB)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Manifest{}, err
	}
	staging, err := os.MkdirTemp(dir, ".sasmita-restore-")
	if err != nil {
		return Manifest{}, err
	}
	defer os.RemoveAll(staging)

	if err := extract(archive, staging); err != nil {
		return Manifest{}, err
	}
	manifest, err := readManifest(staging)
	if err != nil {
		return Manifest{}, err
	}
	if err := verifyFiles(staging, manifest); err != nil {
		return Manifest{}, err
	}
	stagedDB := filepath.Join(staging, DBName)
	if _, err := os.Stat(stagedDB); err != nil {
		return Manifest{}, ErrInvalidArchive
	}

	db, err := sqlite.Open(stagedDB)
	if err != nil {
		return Manifest{}, fmt.Errorf("open restored database: %w", err)
	}
	counts, err := countRows(db)
	if err != nil {
		_ = db.Close()
		return Manifest{}, ErrInvalidArchive
	}
	if counts != manifest.Counts {
		_ = db.Close()
		return Manifest{}, fmt.Errorf("%w: record counts do not match", ErrInvalidArchive)
	}
	if err := s.migrator().Migrate(db); err != nil {
		_ = db.Close()
		return Manifest{}, fmt.Errorf("migrate restored database: %w", err)
	}
	version, err := migrations.Version(db)
	if err != nil {
		_ = db.Close()
		return Manifest{}, err
	}
	if _, err := db.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		_ = db.Close()
		return Manifest{}, err
	}
	if err := db.Close(); err != nil {
		return Manifest{}, err
	}
	manifest.SchemaVersion = version

	pairs := []struct{ live, staged string }{
		{s.Paths.DB, stagedDB},
		{s.Paths.DB + "-wal", stagedDB + "-wal"},
		{s.Paths.DB + "-shm", stagedDB + "-shm"},
		{s.Paths.Artifacts, filepath.Join(staging, ArtifactsName)},
		{s.Paths.Media, filepath.Join(staging, MediaName)},
	}
	// A ".previous" copy still on disk has not been examined by startup
	// recovery yet (for example after a crash mid-restore). Refuse before
	// touching anything instead of letting the swap delete the only copy of
	// the previous generation. The archive is still validated and the live
	// handle stays open.
	for _, pair := range pairs {
		if _, err := os.Stat(pair.staged); err != nil {
			continue
		}
		if _, err := os.Lstat(pair.live + ".previous"); err == nil {
			return Manifest{}, fmt.Errorf("refusing to restore over unchecked recovery copy %s.previous", pair.live)
		} else if !errors.Is(err, os.ErrNotExist) {
			return Manifest{}, err
		}
	}

	if restoring {
		if err := s.closeLive(); err != nil {
			return Manifest{}, err
		}
	}
	if err := s.handle.transition(HandleSwapping); err != nil {
		return Manifest{}, err
	}
	swapOK := false
	defer func() {
		if !swapOK && s.handle.current() == HandleSwapping {
			_ = s.handle.transition(HandleClosed)
		}
	}()
	// A checkpointed staging copy may have no sidecar; a stale WAL from the old
	// database must never be replayed onto the restored one.
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(stagedDB + suffix); errors.Is(err, os.ErrNotExist) {
			_ = os.Remove(s.Paths.DB + suffix)
		}
	}
	for _, pair := range pairs {
		if err := swapPath(pair.live, pair.staged); err != nil {
			return Manifest{}, err
		}
	}
	if _, err := s.openLive(); err != nil {
		return Manifest{}, err
	}
	swapOK = true
	return manifest, nil
}

// Usage sums file sizes without opening the database, so Settings can show it
// while a run is streaming.
func (s *Service) Usage() (Usage, error) {
	history := fileSize(s.Paths.DB) + fileSize(s.Paths.DB+"-wal")
	artifacts, err := dirSize(s.Paths.Artifacts)
	if err != nil {
		return Usage{}, err
	}
	media, err := dirSize(s.Paths.Media)
	if err != nil {
		return Usage{}, err
	}
	return Usage{
		HistoryBytes:   history,
		ArtifactsBytes: artifacts,
		MediaBytes:     media,
		TotalBytes:     history + artifacts + media,
	}, nil
}

// Counts returns row counts for the bug-report diagnostics payload. A missing
// or unreadable handle counts as zero rows rather than an error: diagnostics
// must never block filing a bug report.
func (s *Service) Counts() Counts {
	db := s.DB()
	if db == nil {
		return Counts{}
	}
	counts, err := countRows(db)
	if err != nil {
		return Counts{}
	}
	return counts
}

func countRows(db *sql.DB) (Counts, error) {
	var counts Counts
	for _, row := range []struct {
		table string
		dest  *int
	}{
		{"conversations", &counts.Conversations},
		{"approvals", &counts.Approvals},
		{"artifacts", &counts.Artifacts},
		{"media_items", &counts.Media},
	} {
		exists, err := tableExists(db, row.table)
		if err != nil {
			return Counts{}, err
		}
		if !exists {
			// A pre-migration snapshot and an older backup may not have every
			// table yet; a missing table counts as zero rows.
			continue
		}
		if err := db.QueryRow(`SELECT COUNT(*) FROM ` + row.table).Scan(row.dest); err != nil {
			return Counts{}, err
		}
	}
	return counts, nil
}

func tableExists(db *sql.DB, name string) (bool, error) {
	var found int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, name).Scan(&found); err != nil {
		return false, err
	}
	return found > 0, nil
}

func copyTree(dstRoot, srcRoot string) error {
	if err := os.MkdirAll(dstRoot, 0o700); err != nil {
		return err
	}
	if _, err := os.Stat(srcRoot); err != nil {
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
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		out, err := os.OpenFile(target, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
		if err != nil {
			_ = src.Close()
			return err
		}
		_, copyErr := io.Copy(out, src)
		srcErr := src.Close()
		closeErr := out.Close()
		if copyErr != nil {
			return copyErr
		}
		if srcErr != nil {
			return srcErr
		}
		return closeErr
	})
}

func checksumTree(root string) (map[string]string, error) {
	files := make(map[string]string)
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		sum, err := checksum(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		files[filepath.ToSlash(rel)] = sum
		return nil
	})
	return files, err
}

func checksum(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

func pack(root, dest string) error {
	tmp := dest + ".tmp"
	if err := os.Remove(tmp); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		name := filepath.ToSlash(rel)
		if entry.IsDir() {
			return tw.WriteHeader(&tar.Header{Name: name + "/", Mode: 0o700, Typeflag: tar.TypeDir})
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size()}); err != nil {
			return err
		}
		src, err := os.Open(path)
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(tw, src)
		closeErr := src.Close()
		if copyErr != nil {
			return copyErr
		}
		return closeErr
	})
	if err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = file.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		_ = file.Close()
		return err
	}
	if err := gz.Close(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, dest)
}

func extract(archive, dest string) error {
	file, err := os.Open(archive)
	if err != nil {
		return ErrInvalidArchive
	}
	defer file.Close()
	gz, err := gzip.NewReader(file)
	if err != nil {
		return ErrInvalidArchive
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	var written int64
	for {
		header, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return ErrInvalidArchive
		}
		name := filepath.Clean(header.Name)
		if filepath.IsAbs(header.Name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return ErrInvalidArchive
		}
		target := filepath.Join(dest, name)
		switch header.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o700); err != nil {
				return ErrInvalidArchive
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return ErrInvalidArchive
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return ErrInvalidArchive
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, maxArchiveBytes-written+1))
			closeErr := out.Close()
			written += n
			if copyErr != nil || closeErr != nil || written > maxArchiveBytes {
				return ErrInvalidArchive
			}
		default:
			// Symlinks, hard links and devices never belong in a backup.
			return ErrInvalidArchive
		}
	}
}

func readManifest(root string) (Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(root, ManifestName))
	if err != nil {
		return Manifest{}, ErrInvalidArchive
	}
	var manifest Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil || manifest.Format != Format {
		return Manifest{}, ErrInvalidArchive
	}
	return manifest, nil
}

func verifyFiles(root string, manifest Manifest) error {
	files, err := checksumTree(root)
	if err != nil {
		return ErrInvalidArchive
	}
	delete(files, ManifestName)
	if len(files) != len(manifest.Files) {
		return ErrInvalidArchive
	}
	for name, want := range manifest.Files {
		got, ok := files[name]
		if !ok || got != want {
			return ErrInvalidArchive
		}
	}
	if _, ok := manifest.Files[DBName]; !ok {
		return ErrInvalidArchive
	}
	return nil
}

// swapPath replaces one path with its staged counterpart. Each rename is
// atomic; a failure on this path rolls its own rename back before returning.
func swapPath(live, staged string) error {
	if _, err := os.Stat(staged); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	previous := live + ".previous"
	// Never delete a ".previous" copy this swap did not create: startup
	// recovery owns examining it. The copy created below is this swap's own
	// and is removed on success.
	if _, err := os.Lstat(previous); err == nil {
		return fmt.Errorf("refusing to replace %s: unchecked recovery copy %s.previous exists", live, live)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, err := os.Stat(live); err == nil {
		if err := os.Rename(live, previous); err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(staged, live); err != nil {
		_ = os.Rename(previous, live)
		return err
	}
	_ = os.RemoveAll(previous)
	return nil
}

func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func dirSize(root string) (int64, error) {
	var total int64
	err := filepath.WalkDir(root, func(_ string, entry fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		total += info.Size()
		return nil
	})
	return total, err
}
