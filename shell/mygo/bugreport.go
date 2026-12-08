package main

import (
	"context"
	"errors"
	"net/url"
	"strings"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/egoist/mygo"
)

// The in-app bug report (#176) may only open this repository's issue tracker
// in the OS browser. Anything else is rejected before it reaches the shell.
const (
	bugReportURLScheme     = "https"
	bugReportURLHost       = "github.com"
	bugReportURLPathPrefix = "/amaldevice/Sasmita"
)

// openExternalFunc opens a URL in the OS browser. It is a variable so tests
// can stub it; production uses the MyGo shell module.
var openExternalFunc = mygo.Shell.OpenExternal

// validateExternalURL allows only https://github.com/amaldevice/Sasmita…
// addresses: the bug-report dialog must not become an open redirect.
func validateExternalURL(raw string) error {
	parsed, err := url.Parse(raw)
	if err != nil {
		return errors.New("external URL is not an allowed GitHub issues address")
	}
	if parsed.Scheme != bugReportURLScheme ||
		!strings.EqualFold(parsed.Host, bugReportURLHost) ||
		!strings.HasPrefix(parsed.Path, bugReportURLPathPrefix) {
		return errors.New("external URL is not an allowed GitHub issues address")
	}
	return nil
}

// GetBugReport exposes the safe diagnostics payload for the in-app dialog.
func (s *shellService) GetBugReport(ctx context.Context) (desktop.BugReportDTO, error) {
	return s.bindings.GetBugReport(ctx)
}

// OpenExternalURL opens a validated bug-report issue in the OS browser.
func (s *shellService) OpenExternalURL(_ context.Context, raw string) error {
	if err := validateExternalURL(raw); err != nil {
		return err
	}
	return openExternalFunc(raw)
}
