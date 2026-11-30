package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	mcpmgr "github.com/amaldevice/sasmita/internal/mcp"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// newMCPLifecycleHarness reuses the fake STDIO server from the seam-1 suite but
// injects a short reaper tick so idle races are deterministic. Zero-value
// ManagerConfig fields keep their production defaults.
func newMCPLifecycleHarness(t *testing.T, idleTick time.Duration) (*mcpmgr.Manager, *mcpMemorySecrets) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "lifecycle.db")
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	keyStore := &mcpMemorySecrets{values: map[string]string{}}
	mgr := mcpmgr.NewManager(mcpmgr.ManagerConfig{
		Store:         repositories.New(db),
		Secrets:       keyStore,
		Now:           time.Now,
		NewID:         func() string { return fmt.Sprintf("mcp-life-%d", time.Now().UnixNano()) },
		TerminateWait: 200 * time.Millisecond,
		IdleTick:      idleTick,
	})
	t.Cleanup(func() { _ = mgr.Close() })
	return mgr, keyStore
}

func waitMCPProcessAppears(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("fake MCP server did not publish its PID at %s", path)
}

type mcpCallOutcome struct {
	output string
	err    error
}

// TestMCPLifecycleStatusSequence is the add -> test -> enable -> test ->
// disable -> remove oracle. Every prefix asserts the displayed status, that a
// disabled server never carries an error, and that the failure text survives
// in lastTest for the result panel.
func TestMCPLifecycleStatusSequence(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newMCPLifecycleHarness(t, time.Second)

	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "missing", Command: filepath.Join(t.TempDir(), "no-such-server"),
		StartupTimeout: 200 * time.Millisecond, CallTimeout: time.Second,
		IdleTimeout: time.Second, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	viewOf := func(want domain.MCPStatus) domain.MCPServerView {
		t.Helper()
		views, err := mgr.List(ctx)
		if err != nil || len(views) != 1 {
			t.Fatalf("List = %+v (err %v)", views, err)
		}
		if views[0].Status != want {
			t.Fatalf("status = %q, want %q", views[0].Status, want)
		}
		return views[0]
	}

	viewOf(domain.MCPStatusDisabled)

	failed, err := mgr.Test(ctx, server.ID)
	if err != nil || failed.OK {
		t.Fatalf("Test on disabled server = %+v (err %v)", failed, err)
	}
	view := viewOf(domain.MCPStatusDisabled)
	if view.Error != "" {
		t.Fatalf("failed test on a disabled server reported error %q", view.Error)
	}
	if view.LastTest == nil || view.LastTest.OK || !strings.Contains(view.LastTest.Message, "Could not start") {
		t.Fatalf("lastTest was not kept for the result panel: %+v", view.LastTest)
	}

	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	viewOf(domain.MCPStatusEnabled)

	failed, err = mgr.Test(ctx, server.ID)
	if err != nil || failed.OK {
		t.Fatalf("Test on enabled server = %+v (err %v)", failed, err)
	}
	view = viewOf(domain.MCPStatusError)
	if view.Error == "" {
		t.Fatal("failed test on an enabled server did not surface an error")
	}

	if err := mgr.Disable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	view = viewOf(domain.MCPStatusDisabled)
	if view.Error != "" {
		t.Fatalf("Disable left stale error %q", view.Error)
	}
	if view.LastTest == nil || !strings.Contains(view.LastTest.Message, "Could not start") {
		t.Fatalf("Disable discarded the failure text: %+v", view.LastTest)
	}

	if err := mgr.Remove(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	views, err := mgr.List(ctx)
	if err != nil || len(views) != 0 {
		t.Fatalf("List after Remove = %+v (err %v)", views, err)
	}

	// Every public method fails closed after shutdown.
	if err := mgr.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Test(ctx, server.ID); err == nil {
		t.Fatal("Test after Close must fail")
	}
	if _, err := mgr.List(ctx); err == nil {
		t.Fatal("List after Close must fail")
	}
}

// A Test that was in flight when Disable ran must not resurrect its error
// after the disable committed.
func TestMCPLifecycleDisableRacesInFlightTest(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newMCPLifecycleHarness(t, time.Second)
	pidFile := filepath.Join(t.TempDir(), "pid")
	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "hung", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env:            map[string]string{mcpFakeServerEnv: "hang", mcpPIDFileEnv: pidFile},
		StartupTimeout: 400 * time.Millisecond, CallTimeout: time.Second,
		IdleTimeout: time.Second, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}

	type testOutcome struct {
		result domain.MCPTestResult
		err    error
	}
	done := make(chan testOutcome, 1)
	go func() {
		result, err := mgr.Test(ctx, server.ID)
		done <- testOutcome{result, err}
	}()
	waitMCPProcessAppears(t, pidFile)

	if err := mgr.Disable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.err != nil || out.result.OK {
		t.Fatalf("in-flight test = %+v (err %v)", out.result, out.err)
	}

	views, err := mgr.List(ctx)
	if err != nil || len(views) != 1 {
		t.Fatalf("List = %+v (err %v)", views, err)
	}
	if views[0].Status != domain.MCPStatusDisabled || views[0].Error != "" {
		t.Fatalf("stale test error survived Disable: %+v", views[0])
	}
	if views[0].LastTest != nil {
		t.Fatalf("stale test result committed after Disable: %+v", views[0].LastTest)
	}
	waitProcessGone(t, mcpPID(t, pidFile))
}

// The idle reaper must not close a session while a call holds a semaphore
// slot or is queued for one. With Concurrency:1 the second call waits; several
// short reaper ticks must leave the first call's process alive and let both
// calls finish against the same session.
func TestMCPLifecycleReapDoesNotRaceQueuedCall(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newMCPLifecycleHarness(t, 10*time.Millisecond)
	pidFile := filepath.Join(t.TempDir(), "pid")
	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "fake", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env:            map[string]string{mcpFakeServerEnv: "server", mcpPIDFileEnv: pidFile},
		StartupTimeout: 5 * time.Second, CallTimeout: 5 * time.Second,
		IdleTimeout: 100 * time.Millisecond, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}

	first := make(chan mcpCallOutcome, 1)
	go func() {
		output, err := mgr.CallTool(ctx, server.ID, "slow", json.RawMessage(`{}`))
		first <- mcpCallOutcome{output, err}
	}()
	waitMCPProcessAppears(t, pidFile)
	time.Sleep(50 * time.Millisecond) // the first call is now in flight

	second := make(chan mcpCallOutcome, 1)
	go func() {
		output, err := mgr.CallTool(ctx, server.ID, "ping", json.RawMessage(`{}`))
		second <- mcpCallOutcome{output, err}
	}()
	time.Sleep(300 * time.Millisecond) // several reaper ticks elapse
	waitProcessAlive(t, mcpPID(t, pidFile))

	f := <-first
	if f.err != nil || !strings.Contains(f.output, "too late") {
		t.Fatalf("in-flight call = %q (err %v)", f.output, f.err)
	}
	s := <-second
	if s.err != nil || !strings.Contains(s.output, "pong") {
		t.Fatalf("queued call = %q (err %v)", s.output, s.err)
	}
}

// Remove while a call waits must fail the waiter closed and leave no orphan
// session or process behind.
func TestMCPLifecycleRemoveFailsQueuedCall(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newMCPLifecycleHarness(t, time.Second)
	pidFile := filepath.Join(t.TempDir(), "pid")
	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "fake", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env:            map[string]string{mcpFakeServerEnv: "server", mcpPIDFileEnv: pidFile},
		StartupTimeout: 5 * time.Second, CallTimeout: 5 * time.Second,
		IdleTimeout: time.Second, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}

	first := make(chan mcpCallOutcome, 1)
	go func() {
		output, err := mgr.CallTool(ctx, server.ID, "slow", json.RawMessage(`{}`))
		first <- mcpCallOutcome{output, err}
	}()
	waitMCPProcessAppears(t, pidFile)
	time.Sleep(50 * time.Millisecond)

	second := make(chan mcpCallOutcome, 1)
	go func() {
		output, err := mgr.CallTool(ctx, server.ID, "ping", json.RawMessage(`{}`))
		second <- mcpCallOutcome{output, err}
	}()
	time.Sleep(20 * time.Millisecond) // let the second call queue on conn.sem

	if err := mgr.Remove(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	s := <-second
	if s.err == nil {
		t.Fatalf("queued call ran after Remove: %q", s.output)
	}
	<-first
	waitProcessGone(t, mcpPID(t, pidFile))
	views, err := mgr.List(ctx)
	if err != nil || len(views) != 0 {
		t.Fatalf("List after Remove = %+v (err %v)", views, err)
	}
}

// Closing with a call in flight drains the session and every later operation
// fails closed instead of opening a new connection.
func TestMCPLifecycleCloseFailsClosed(t *testing.T) {
	ctx := context.Background()
	mgr, _ := newMCPLifecycleHarness(t, time.Second)
	pidFile := filepath.Join(t.TempDir(), "pid")
	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "fake", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env:            map[string]string{mcpFakeServerEnv: "server", mcpPIDFileEnv: pidFile},
		StartupTimeout: 5 * time.Second, CallTimeout: 5 * time.Second,
		IdleTimeout: time.Second, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.CallTool(ctx, server.ID, "ping", json.RawMessage(`{}`)); err != nil {
		t.Fatal(err)
	}
	pid := mcpPID(t, pidFile)

	inFlight := make(chan mcpCallOutcome, 1)
	go func() {
		output, err := mgr.CallTool(ctx, server.ID, "slow", json.RawMessage(`{}`))
		inFlight <- mcpCallOutcome{output, err}
	}()
	time.Sleep(50 * time.Millisecond)

	if err := mgr.Close(); err != nil {
		t.Fatal(err)
	}
	<-inFlight
	waitProcessGone(t, pid)

	if _, err := mgr.Test(ctx, server.ID); err == nil {
		t.Fatal("Test after Close must fail closed")
	}
	if _, err := mgr.List(ctx); err == nil {
		t.Fatal("List after Close must fail closed")
	}
	if err := mgr.Enable(ctx, server.ID); err == nil {
		t.Fatal("Enable after Close must fail closed")
	}
	if err := mgr.Disable(ctx, server.ID); err == nil {
		t.Fatal("Disable after Close must fail closed")
	}
	if err := mgr.Remove(ctx, server.ID); err == nil {
		t.Fatal("Remove after Close must fail closed")
	}
	if _, err := mgr.CallTool(ctx, server.ID, "ping", json.RawMessage(`{}`)); err == nil {
		t.Fatal("CallTool after Close must fail closed")
	}
	if _, err := mgr.Add(ctx, domain.AddMCPServerRequest{Name: "late", Command: "/bin/true"}); err == nil {
		t.Fatal("Add after Close must fail closed")
	}
}
