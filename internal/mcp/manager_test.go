package mcp

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
)

// The transition table is the single authority for MCP server lifecycle
// changes. These cases pin both the edges the manager relies on and the edges
// it must refuse; an illegal edge must carry domain.ErrIllegalTransition.
func TestServerStateTransitions(t *testing.T) {
	legal := []struct{ from, to serverState }{
		{serverDisabled, serverEnabled},
		{serverDisabled, serverConnecting},
		{serverDisabled, serverRemoved},
		{serverEnabled, serverConnecting},
		{serverEnabled, serverDisabled},
		{serverEnabled, serverError},
		{serverEnabled, serverRemoved},
		{serverConnecting, serverConnected},
		{serverConnecting, serverDisabled},
		{serverConnecting, serverError},
		{serverConnecting, serverRemoved},
		{serverConnected, serverDraining},
		{serverConnected, serverDisabled},
		{serverConnected, serverError},
		{serverConnected, serverRemoved},
		{serverDraining, serverEnabled},
		{serverDraining, serverDisabled},
		{serverDraining, serverRemoved},
		{serverError, serverEnabled},
		{serverError, serverConnecting},
		{serverError, serverDisabled},
		{serverError, serverRemoved},
	}
	for _, tc := range legal {
		if err := canTransition(tc.from, tc.to); err != nil {
			t.Errorf("canTransition(%s -> %s) = %v, want nil", tc.from, tc.to, err)
		}
	}

	illegal := []struct{ from, to serverState }{
		{serverRemoved, serverEnabled},
		{serverRemoved, serverDisabled},
		{serverRemoved, serverConnected},
		{serverDisabled, serverConnected},
		{serverEnabled, serverConnected},
		{serverDraining, serverConnected},
	}
	for _, tc := range illegal {
		if err := canTransition(tc.from, tc.to); !errors.Is(err, domain.ErrIllegalTransition) {
			t.Errorf("canTransition(%s -> %s) = %v, want ErrIllegalTransition", tc.from, tc.to, err)
		}
	}
}

func TestSessionStateTransitions(t *testing.T) {
	legal := []struct{ from, to sessionState }{
		{sessionAbsent, sessionConnecting},
		{sessionConnecting, sessionActive},
		{sessionConnecting, sessionClosed},
		{sessionActive, sessionDraining},
		{sessionActive, sessionClosed},
		{sessionDraining, sessionClosed},
	}
	for _, tc := range legal {
		if err := canTransitionSession(tc.from, tc.to); err != nil {
			t.Errorf("canTransitionSession(%s -> %s) = %v, want nil", tc.from, tc.to, err)
		}
	}
	illegal := []struct{ from, to sessionState }{
		{sessionAbsent, sessionActive},
		{sessionClosed, sessionActive},
		{sessionDraining, sessionActive},
		{sessionActive, sessionConnecting},
	}
	for _, tc := range illegal {
		if err := canTransitionSession(tc.from, tc.to); !errors.Is(err, domain.ErrIllegalTransition) {
			t.Errorf("canTransitionSession(%s -> %s) = %v, want ErrIllegalTransition", tc.from, tc.to, err)
		}
	}
}

// Status derivation has one authority. A disabled server must never report
// error, even when a stale error record or an error state survives in memory.
func TestDeriveStatus(t *testing.T) {
	enabled := &domain.MCPServer{Enabled: true}
	disabled := &domain.MCPServer{Enabled: false}
	cases := []struct {
		name   string
		rt     *serverRuntime
		server *domain.MCPServer
		want   domain.MCPStatus
	}{
		{"disabled", &serverRuntime{state: serverDisabled}, disabled, domain.MCPStatusDisabled},
		{"disabled with stale error record", &serverRuntime{state: serverDisabled, err: "boom"}, disabled, domain.MCPStatusDisabled},
		{"disabled flag beats error state", &serverRuntime{state: serverError, err: "boom"}, disabled, domain.MCPStatusDisabled},
		{"no runtime, disabled", nil, disabled, domain.MCPStatusDisabled},
		{"no runtime, enabled is lazy", nil, enabled, domain.MCPStatusEnabled},
		{"enabled", &serverRuntime{state: serverEnabled}, enabled, domain.MCPStatusEnabled},
		{"draining still shows connected", &serverRuntime{state: serverDraining, conn: &connection{}}, enabled, domain.MCPStatusConnected},
		{"connected", &serverRuntime{state: serverConnected, conn: &connection{}}, enabled, domain.MCPStatusConnected},
		{"error", &serverRuntime{state: serverError, err: "boom"}, enabled, domain.MCPStatusError},
		{"removed never shows error", &serverRuntime{state: serverRemoved, err: "boom"}, enabled, domain.MCPStatusDisabled},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deriveStatus(tc.rt, tc.server); got != tc.want {
				t.Fatalf("deriveStatus = %q, want %q", got, tc.want)
			}
		})
	}
}

// A Test performs network I/O before it commits. A concurrent Disable/Enable/
// Remove/Close bumps the generation; the stale result must be returned to the
// caller but must not be written into shared state.
func TestCommitTestRejectsStaleGeneration(t *testing.T) {
	m := &Manager{
		runtimes: map[string]*serverRuntime{"s1": {state: serverError, gen: 5, err: "old failure"}},
		cfg:      ManagerConfig{Now: func() time.Time { return time.Unix(0, 0) }},
	}
	rt := m.runtimes["s1"]
	failure := domain.MCPTestResult{OK: false, Message: "still broken"}

	got := m.commitTest("s1", 4, true, failure)
	if got.Message != failure.Message {
		t.Fatalf("caller result = %q, want %q", got.Message, failure.Message)
	}
	if rt.gen != 5 || rt.err != "old failure" || rt.state != serverError {
		t.Fatalf("stale commit mutated runtime: %+v", rt)
	}

	// A fresh failure on an enabled server is recorded as the displayed error.
	m.commitTest("s1", 5, true, failure)
	if rt.err != "still broken" || rt.state != serverError {
		t.Fatalf("fresh failure was not recorded: %+v", rt)
	}

	// A fresh success clears the error and returns to the lazy enabled state.
	m.commitTest("s1", 5, true, domain.MCPTestResult{OK: true, Message: "ok"})
	if rt.err != "" || rt.state != serverEnabled || !rt.lastTest.OK {
		t.Fatalf("fresh success did not clear error: %+v", rt)
	}

	// An explicit failed test on a disabled server records lastTest (the result
	// panel still shows why it failed) but never records an error status. Disable
	// and Remove, unlike this test, clear the recorded result.
	rt.state, rt.gen, rt.err = serverDisabled, 6, ""
	m.commitTest("s1", 6, false, failure)
	if rt.err != "" {
		t.Fatalf("disabled server recorded error %q", rt.err)
	}
	if rt.lastTest.OK || !strings.Contains(rt.lastTest.Message, "still broken") {
		t.Fatalf("disabled server lost its last test: %+v", rt.lastTest)
	}
}

// Close must disable every subsequent public method, and re-entry to Close is
// a no-op rather than a double close of channels.
func TestCloseIsIdempotentAndFailsClosed(t *testing.T) {
	m := NewManager(ManagerConfig{})
	if err := m.Close(); err != nil {
		t.Fatalf("first Close: %v", err)
	}
	if err := m.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
	if err := m.failClosed(); !errors.Is(err, errManagerClosed) {
		t.Fatalf("failClosed after Close = %v, want errManagerClosed", err)
	}
}
