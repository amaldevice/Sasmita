package repositories

import (
	"context"
	"strings"
	"time"
)

// isBusyError reports SQLITE_BUSY / database-is-locked contention between two
// SQLite handles on the same file (e.g. a pause-cancelled drafting goroutine
// finishing its run while a fresh handle resumes on the same path).
// PRAGMA busy_timeout does not cover WAL snapshot upgrades, so callers retry
// these instead of failing the run.
func isBusyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "database is locked") || strings.Contains(msg, "sqlite_busy")
}

// withBusyRetry runs fn up to attempts times, retrying only busy contention.
// State errors (ErrIllegalTransition/ErrNotFound/ErrTerminalRun) return
// immediately; only a busy lock waits and retries.
func withBusyRetry(ctx context.Context, attempts int, fn func() error) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); !isBusyError(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(5*(i+1)) * time.Millisecond):
		}
	}
	return err
}
