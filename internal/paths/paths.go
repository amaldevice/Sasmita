// Package paths resolves the one app data home and moves the legacy user
// config directory into it once. Every consumer gets its paths from Ensure so
// the database, artifacts, media, backups and config cannot drift apart.
package paths

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/configfile"
)

const (
	EnvHome   = "SASMITA_HOME"
	EnvDB     = "SASMITA_DB_PATH"
	EnvConfig = "SASMITA_CONFIG"
	Marker    = ".migrated-v1"
)

// Layout is the resolved set of app data paths. Artifacts, Media and
// AutomaticBackups are siblings of DB, including when DB comes from an env
// override; Config keeps configfile.ResolvePath's own precedence.
type Layout struct {
	Home             string
	DB               string
	Config           string
	Artifacts        string
	Media            string
	AutomaticBackups string
}

// NewHome is the v1 app home, ~/.sasmita.
func NewHome() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("user home: %w", err)
	}
	if !filepath.IsAbs(home) {
		return "", fmt.Errorf("user home %q is not absolute", home)
	}
	return filepath.Join(home, ".sasmita"), nil
}

// LegacyHome is the pre-v1 app directory, os.UserConfigDir()/Sasmita.
func LegacyHome() (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("user config dir: %w", err)
	}
	return filepath.Join(dir, "Sasmita"), nil
}

// Ensure resolves the home, migrates a legacy directory at most once and
// returns the final paths. An explicit SASMITA_HOME is used verbatim and is
// never migrated into.
func Ensure() (Layout, error) {
	home, err := resolveHome()
	if err != nil {
		return Layout{}, err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return Layout{}, err
	}
	db := strings.TrimSpace(os.Getenv(EnvDB))
	if db == "" {
		db = filepath.Join(home, "sasmita.db")
	}
	data := filepath.Dir(db)
	layout := Layout{
		Home:             home,
		DB:               db,
		Config:           configfile.ResolvePath(home),
		Artifacts:        filepath.Join(data, "artifacts"),
		Media:            filepath.Join(data, "media"),
		AutomaticBackups: filepath.Join(data, backup.AutoDirName),
	}
	for _, dir := range []string{layout.Artifacts, layout.Media, layout.AutomaticBackups} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Layout{}, err
		}
	}
	if err := ensureMarker(home); err != nil {
		return Layout{}, err
	}
	return layout, nil
}

func resolveHome() (string, error) {
	if raw := strings.TrimSpace(os.Getenv(EnvHome)); raw != "" {
		if !filepath.IsAbs(raw) {
			return "", fmt.Errorf("%s must be an absolute path, got %q", EnvHome, raw)
		}
		return filepath.Clean(raw), nil
	}
	home, err := NewHome()
	if err != nil {
		return "", err
	}
	// Only the marker makes a home "already handled". A directory left behind
	// by a failed marker write must not skip migration forever.
	if exists(filepath.Join(home, Marker)) {
		return home, nil
	}
	legacy, err := LegacyHome()
	if err != nil {
		return "", err
	}
	if exists(legacy) {
		if err := migrateLegacy(legacy, home); err != nil {
			return "", err
		}
	}
	return home, nil
}

// ensureMarker completes the one-time setup for a fresh home, so the next
// launch cannot mistake it for a directory that still needs migration.
func ensureMarker(home string) error {
	marker := filepath.Join(home, Marker)
	if _, err := os.Lstat(marker); err == nil {
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("write migration marker: %w", err)
	}
	_, writeErr := io.WriteString(file, time.Now().UTC().Format(time.RFC3339Nano)+"\n")
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
