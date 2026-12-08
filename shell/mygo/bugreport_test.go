package main

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// The dialog must never become an open redirect: only this repo's issue
// tracker may be opened in the OS browser.
func TestValidateExternalURL(t *testing.T) {
	valid := []string{
		"https://github.com/amaldevice/Sasmita/issues/new?labels=bug",
		"https://github.com/amaldevice/Sasmita/issues/new?labels=bug&title=hi",
		"https://github.com/amaldevice/Sasmita/issues/123",
		"https://github.com/amaldevice/Sasmita",
	}
	for _, raw := range valid {
		if err := validateExternalURL(raw); err != nil {
			t.Errorf("validateExternalURL(%q) = %v, want nil", raw, err)
		}
	}
	invalid := []string{
		"",
		"http://github.com/amaldevice/Sasmita/issues/new",
		"https://github.com.evil.com/amaldevice/Sasmita/issues",
		"https://gitlab.com/amaldevice/Sasmita/issues",
		"https://github.com/other/repo/issues",
		"https://github.com/amaldevice/Other/issues",
		"javascript:alert(1)",
		"file:///etc/passwd",
	}
	for _, raw := range invalid {
		if err := validateExternalURL(raw); err == nil {
			t.Errorf("validateExternalURL(%q) = nil, want an error", raw)
		}
	}
}

// A rejected URL never reaches the OS browser.
func TestOpenExternalURLRejectsBeforeBrowser(t *testing.T) {
	called := false
	previous := openExternalFunc
	openExternalFunc = func(string) error { called = true; return nil }
	defer func() { openExternalFunc = previous }()

	if err := (&shellService{}).OpenExternalURL(context.Background(), "https://evil.example.com/x"); err == nil {
		t.Fatal("OpenExternalURL(evil) = nil, want an error")
	}
	if called {
		t.Fatal("rejected URL reached the OS browser")
	}
}

// An allowed URL is handed to the OS browser unchanged.
func TestOpenExternalURLPassesAllowedURL(t *testing.T) {
	var got string
	previous := openExternalFunc
	openExternalFunc = func(raw string) error { got = raw; return nil }
	defer func() { openExternalFunc = previous }()

	const raw = "https://github.com/amaldevice/Sasmita/issues/new?labels=bug"
	if err := (&shellService{}).OpenExternalURL(context.Background(), raw); err != nil {
		t.Fatal(err)
	}
	if got != raw {
		t.Fatalf("browser got %q, want %q", got, raw)
	}
}

// Browser failures surface so the dialog can offer the copy fallback.
func TestOpenExternalURLSurfacesBrowserError(t *testing.T) {
	previous := openExternalFunc
	openExternalFunc = func(string) error { return errors.New("no browser") }
	defer func() { openExternalFunc = previous }()

	err := (&shellService{}).OpenExternalURL(context.Background(), "https://github.com/amaldevice/Sasmita/issues/new")
	if err == nil || !strings.Contains(err.Error(), "no browser") {
		t.Fatalf("OpenExternalURL = %v, want the browser error", err)
	}
}
