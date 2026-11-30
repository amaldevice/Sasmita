package mcp

import (
	"errors"
	"fmt"

	"github.com/amaldevice/sasmita/internal/domain"
)

var (
	errManagerClosed = errors.New("MCP manager is closed")
	errStaleSession  = errors.New("MCP session changed while the call was waiting")
)

// serverState is the process-local lifecycle of one configured server. The
// persisted Enabled flag is the user's intent; this is the live state derived
// from it plus sessions, tests and shutdown. Modelled after domain.RunStatus.
type serverState uint8

const (
	serverDisabled serverState = iota // configured, user disabled
	serverEnabled                     // lazy: no session until first use
	serverConnecting                  // a single-flight connect is in progress
	serverConnected                   // live session
	serverDraining                    // closing; calls may no longer start
	serverError                       // last test failed while enabled
	serverRemoved                     // deleted; terminal
)

func (s serverState) String() string {
	switch s {
	case serverDisabled:
		return "disabled"
	case serverEnabled:
		return "enabled"
	case serverConnecting:
		return "connecting"
	case serverConnected:
		return "connected"
	case serverDraining:
		return "draining"
	case serverError:
		return "error"
	case serverRemoved:
		return "removed"
	default:
		return fmt.Sprintf("serverState(%d)", s)
	}
}

// legalTransitions is the explicit MCP lifecycle graph. Remove and disabled
// are sinks except for the re-enable edge out of disabled; draining returns to
// the lazy enabled state once its session is closed.
var legalTransitions = map[serverState]map[serverState]bool{
	serverDisabled:   {serverEnabled: true, serverConnecting: true, serverRemoved: true},
	serverEnabled:    {serverConnecting: true, serverDisabled: true, serverError: true, serverRemoved: true},
	serverConnecting: {serverConnected: true, serverDisabled: true, serverError: true, serverRemoved: true},
	serverConnected:  {serverDraining: true, serverDisabled: true, serverError: true, serverRemoved: true},
	serverDraining:   {serverEnabled: true, serverDisabled: true, serverRemoved: true},
	serverError:      {serverConnecting: true, serverEnabled: true, serverDisabled: true, serverRemoved: true},
	serverRemoved:    {},
}

// canTransition rejects an illegal edge with the same error the SQLite run
// status repository uses, so callers handle every state machine uniformly.
func canTransition(from, to serverState) error {
	if legalTransitions[from][to] {
		return nil
	}
	return fmt.Errorf("%w: mcp server %s -> %s", domain.ErrIllegalTransition, from, to)
}

// sessionState tracks an individual SDK session from connect to close. It is
// distinct from serverState: a server can be enabled while its session is
// absent (lazy connect) or draining (reaper/Disable in progress).
type sessionState uint8

const (
	sessionAbsent sessionState = iota
	sessionConnecting
	sessionActive
	sessionDraining
	sessionClosed
)

func (s sessionState) String() string {
	switch s {
	case sessionAbsent:
		return "absent"
	case sessionConnecting:
		return "connecting"
	case sessionActive:
		return "active"
	case sessionDraining:
		return "draining"
	case sessionClosed:
		return "closed"
	default:
		return fmt.Sprintf("sessionState(%d)", s)
	}
}

var sessionTransitions = map[sessionState]map[sessionState]bool{
	sessionAbsent:     {sessionConnecting: true},
	sessionConnecting: {sessionActive: true, sessionClosed: true},
	sessionActive:     {sessionDraining: true, sessionClosed: true},
	sessionDraining:   {sessionClosed: true},
	sessionClosed:     {},
}

func canTransitionSession(from, to sessionState) error {
	if sessionTransitions[from][to] {
		return nil
	}
	return fmt.Errorf("%w: mcp session %s -> %s", domain.ErrIllegalTransition, from, to)
}

// serverRuntime is the one in-memory record for a server. gen is bumped by
// every lifecycle change made by the user or the reaper; an operation that did
// I/O (Test, connect) commits only when its captured gen is still current.
type serverRuntime struct {
	state    serverState
	gen      uint64
	waiters  int // calls queued on conn.sem
	inFlight int // calls holding conn.sem and executing
	conn     *connection
	lastTest domain.MCPTestResult
	err      string
}

// set applies a legal edge. Callers separately decide whether the change also
// invalidates in-flight operations by bumping gen.
func (rt *serverRuntime) set(to serverState) error {
	if err := canTransition(rt.state, to); err != nil {
		return err
	}
	rt.state = to
	return nil
}

// canStartCall is the shared entry guard. A draining, disabled or removed
// server refuses new execution immediately, without waiting for its session
// to finish closing.
func (rt *serverRuntime) canStartCall() bool {
	switch rt.state {
	case serverEnabled, serverConnecting, serverConnected, serverError:
		return true
	default:
		return false
	}
}

// deriveStatus is the only place that computes the displayed status. The
// persisted disabled flag and the disabled/removed states take precedence over
// any error record, so a disabled server can never display "error".
func deriveStatus(rt *serverRuntime, server *domain.MCPServer) domain.MCPStatus {
	if server == nil || !server.Enabled {
		return domain.MCPStatusDisabled
	}
	if rt == nil {
		return domain.MCPStatusEnabled
	}
	if rt.state == serverDisabled || rt.state == serverRemoved {
		return domain.MCPStatusDisabled
	}
	if rt.err != "" || rt.state == serverError {
		return domain.MCPStatusError
	}
	if rt.state == serverConnected || rt.state == serverDraining {
		return domain.MCPStatusConnected
	}
	return domain.MCPStatusEnabled
}

// commitTest writes a Test outcome only when the generation captured before
// the network I/O is still current. The result is always returned to the
// caller; only shared state is discarded when a Disable/Enable/Remove/Close
// happened in the meantime. An explicit test on a disabled server records
// lastTest (so its failure text is visible) but no error state; the Disable and
// Remove transitions themselves clear the recorded result.
func (m *Manager) commitTest(id string, gen uint64, enabledAtStart bool, result domain.MCPTestResult) domain.MCPTestResult {
	m.mu.Lock()
	defer m.mu.Unlock()
	rt := m.runtimes[id]
	if rt == nil {
		if m.closed {
			return result
		}
		rt = &serverRuntime{state: serverDisabled}
		m.runtimes[id] = rt
	}
	if m.closed || rt.gen != gen || rt.state == serverRemoved {
		return result
	}
	rt.lastTest = result
	if result.OK {
		rt.err = ""
		if rt.state == serverError {
			_ = rt.set(serverEnabled)
		}
		return result
	}
	if enabledAtStart {
		rt.err = result.Message
		// A failed test with no live session is the canonical error state. A
		// live session keeps its connected state; the error still wins in the
		// derived status, matching the existing precedence.
		if rt.conn == nil && rt.state == serverEnabled {
			_ = rt.set(serverError)
		}
	} else {
		rt.err = ""
	}
	return result
}

// failClosed is the shared guard used by every public method after Close.
func (m *Manager) failClosed() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return errManagerClosed
	}
	return nil
}
