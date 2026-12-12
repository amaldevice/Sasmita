package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	mcpmgr "github.com/amaldevice/sasmita/internal/mcp"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

const mcpFinalUsage = `{"input_tokens":11,"output_tokens":3,"cache_creation_input_tokens":0,"cache_read_input_tokens":2}`

func mcpFinalSSE(answer string) string {
	return anthropicStreamWithBlocks(fmt.Sprintf(`[{"type":"text","text":%q}]`, answer), mcpFinalUsage, answer)
}

// newMCPToolsHarness builds the same application service the shell wires: an
// MCP manager registered into the tool registry before the discovery index is
// frozen. The fake STDIO server is already tested and enabled, so its tools
// must be findable through find_tools and callable through call_tool.
func newMCPToolsHarness(t *testing.T, srvURL, profile string) (*appsvc.Service, string, *mcpmgr.Manager) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	keyStore := &mcpMemorySecrets{values: map[string]string{}}
	mgr := mcpmgr.NewManager(mcpmgr.ManagerConfig{
		Store: store, Secrets: keyStore,
		NewID:         func() string { return fmt.Sprintf("mcp-tools-%d", time.Now().UnixNano()) },
		TerminateWait: 300 * time.Millisecond,
	})
	t.Cleanup(func() { _ = mgr.Close() })
	pidFile := filepath.Join(t.TempDir(), "pid")
	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "fake", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env: map[string]string{
			mcpFakeServerEnv: "server",
			mcpPIDFileEnv:    pidFile,
		},
		StartupTimeout:    5 * time.Second,
		CallTimeout:       300 * time.Millisecond,
		IdleTimeout:       5 * time.Second,
		Concurrency:       1,
		PermissionProfile: profile,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := mgr.Test(ctx, server.ID)
	if err != nil || !result.OK {
		t.Fatalf("MCP Test = %+v (err %v)", result, err)
	}
	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	svc := appsvc.New(store, appsvc.Config{
		Provider:      anthropic.Adapter{BaseURL: srvURL, ProviderID: "anthropic"},
		DefaultModel:  "gpt-test",
		CoalesceSize:  8,
		NewID:         newIDGenerator(),
		EnableTools:   true,
		ArtifactsDir:  t.TempDir(),
		ToolOutputCap: 8192,
		MCPTools:      mgr,
	})
	conv, err := svc.CreateConversation(ctx, "p1", "MCP tools", "chat")
	if err != nil {
		t.Fatal(err)
	}
	return svc, conv.ID, mgr
}

// mcpScriptProvider plays scripted turns. The last turn is always a plain
// answer so the run terminates.
func mcpScriptProvider(turns ...string) (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		i := int(calls.Add(1)) - 1
		if i >= len(turns) {
			i = len(turns) - 1
		}
		fmt.Fprint(w, turns[i])
	}))
	return srv, &calls
}

func toolOutput(t *testing.T, events []domain.RunEvent, name string) (string, bool) {
	t.Helper()
	for _, ev := range events {
		if ev.Type != domain.EventToolExecuted {
			continue
		}
		p := payloadOf(t, ev)
		if got, _ := p["name"].(string); got == name {
			output, _ := p["output"].(string)
			return output, true
		}
	}
	return "", false
}

// Seam 1: discovered MCP tools join the local find_tools index with source and
// egress labels. They stay discovery-only — the frozen provider tool list must
// not change mid-conversation (ADR-0001/ADR-0003).
func TestSeam1MCPToolsJoinDiscoveryWithSourceAndEgress(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, discoverySSE("Mencari. ", "mcp-find-1", "find_tools", `{"query":"ping hostile note"}`))
			return
		}
		fmt.Fprint(w, mcpFinalSSE("Selesai."))
	}))
	defer srv.Close()

	svc, convID, _ := newMCPToolsHarness(t, srv.URL, "read_only")
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "cari tool server", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	found, ok := toolOutput(t, events, "find_tools")
	if !ok {
		t.Fatalf("find_tools never executed: %+v", events)
	}
	for _, want := range []string{`"name":"ping"`, `"source":"mcp"`, `"egress":"local"`} {
		if !strings.Contains(found, want) {
			t.Fatalf("find_tools result missing %s: %s", want, found)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) == 0 {
		t.Fatal("provider received no request")
	}
	for _, body := range bodies {
		names := nativeToolNames(t, body)
		if contains(names, "ping") {
			t.Fatalf("MCP tool leaked into the frozen provider list: %v", names)
		}
		if !contains(names, "find_tools") || !contains(names, "call_tool") {
			t.Fatalf("meta-tools missing from the frozen list: %v", names)
		}
	}
}

// Seam 1 (#139): enabling a new MCP server must reach the discovery index so a
// conversation started afterwards can find and call its tools, while an
// already-active conversation keeps the tool list it was frozen with
// (ADR-0001, ADR-0003). The refresh happens without restarting the service.
func TestSeam1MCPToolsRefreshForNewConversationsOnly(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	mgr := mcpmgr.NewManager(mcpmgr.ManagerConfig{
		Store: store, Secrets: &mcpMemorySecrets{values: map[string]string{}},
		NewID:         func() string { return fmt.Sprintf("mcp-refresh-%d", time.Now().UnixNano()) },
		TerminateWait: 300 * time.Millisecond,
	})
	t.Cleanup(func() { _ = mgr.Close() })

	var calls atomic.Int32
	var mu sync.Mutex
	var bodies [][]byte
	turns := []string{
		discoverySSE("Mencari. ", "refresh-1", "find_tools", `{"query":"ping"}`),
		mcpFinalSSE("Belum ada."),
		discoverySSE("Mencari lagi. ", "refresh-2", "find_tools", `{"query":"ping"}`),
		mcpFinalSSE("Ketemu."),
		discoverySSE("Mencari. ", "refresh-3", "find_tools", `{"query":"ping"}`),
		discoverySSE("Memanggil. ", "refresh-4", "call_tool", `{"name":"ping","args":{}}`),
		mcpFinalSSE("Selesai."),
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		i := int(calls.Add(1)) - 1
		if i >= len(turns) {
			i = len(turns) - 1
		}
		fmt.Fprint(w, turns[i])
	}))
	defer srv.Close()

	// The service starts with no MCP server: its index knows only built-ins.
	svc := appsvc.New(store, appsvc.Config{
		Provider:      anthropic.Adapter{BaseURL: srv.URL, ProviderID: "anthropic"},
		DefaultModel:  "gpt-test",
		CoalesceSize:  8,
		NewID:         newIDGenerator(),
		EnableTools:   true,
		ArtifactsDir:  t.TempDir(),
		ToolOutputCap: 8192,
		MCPTools:      mgr,
	})
	convA, err := svc.CreateConversation(ctx, "p1", "MCP refresh", "chat")
	if err != nil {
		t.Fatal(err)
	}
	run := func(conversationID, text string) []domain.RunEvent {
		t.Helper()
		h, err := svc.StartRun(ctx, domain.StartRunRequest{
			ConversationID: conversationID, Text: text, ModelRef: "gpt-test", ModeID: "chat",
		})
		if err != nil {
			t.Fatal(err)
		}
		return drain(t, h)
	}
	if out, ok := toolOutput(t, run(convA.ID, "cari ping"), "find_tools"); !ok || !strings.Contains(out, `"count":0`) {
		t.Fatalf("ping was findable before the server was enabled: %q", out)
	}

	// Add, test, and enable the server while the app is running. Only the
	// explicit refresh is allowed to publish it to discovery.
	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "fake", Command: os.Args[0], Args: []string{"-test.run=^$"},
		Env: map[string]string{
			mcpFakeServerEnv: "server",
			mcpPIDFileEnv:    filepath.Join(t.TempDir(), "pid"),
		},
		StartupTimeout:    5 * time.Second,
		CallTimeout:       300 * time.Millisecond,
		IdleTimeout:       5 * time.Second,
		Concurrency:       1,
		PermissionProfile: "read_only",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result, err := mgr.Test(ctx, server.ID); err != nil || !result.OK {
		t.Fatalf("MCP Test = %+v (err %v)", result, err)
	}
	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.RefreshTools(); err != nil {
		t.Fatalf("RefreshTools: %v", err)
	}

	// The conversation that existed before the enable can now discover it too,
	// but its frozen provider list must be unchanged.
	if out, ok := toolOutput(t, run(convA.ID, "cari ping lagi"), "find_tools"); !ok || !strings.Contains(out, `"name":"ping"`) {
		t.Fatalf("newly enabled MCP tool missing from discovery: %q", out)
	}

	convB, err := svc.CreateConversation(ctx, "p1", "MCP after enable", "chat")
	if err != nil {
		t.Fatal(err)
	}
	events := run(convB.ID, "cari dan panggil ping")
	if out, ok := toolOutput(t, events, "find_tools"); !ok || !strings.Contains(out, `"name":"ping"`) {
		t.Fatalf("new conversation cannot find the MCP tool: %q", out)
	}
	if out, ok := toolOutput(t, events, "ping"); !ok || !strings.Contains(out, "pong") {
		t.Fatalf("new conversation cannot call the MCP tool: %+v", events)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) < len(turns) {
		t.Fatalf("provider saw %d requests, want %d", len(bodies), len(turns))
	}
	base := nativeToolNames(t, bodies[0])
	for i, body := range bodies {
		names := nativeToolNames(t, body)
		if contains(names, "ping") {
			t.Fatalf("request %d leaked the MCP tool into the frozen list: %v", i, names)
		}
		if strings.Join(names, ",") != strings.Join(base, ",") {
			t.Fatalf("request %d tool list changed after refresh: %v != %v", i, names, base)
		}
	}
}

// runMCPCall drives one call_tool envelope at a provider that answers once,
// then finishes. When the profile needs consent, resolve records the decision.
func runMCPCall(t *testing.T, tool, profile string, resolve func(*testing.T, *appsvc.Service, string, *appsvc.RunHandle) []domain.RunEvent) []domain.RunEvent {
	t.Helper()
	ctx := context.Background()
	srv, _ := mcpScriptProvider(
		discoverySSE("Memanggil. ", "mcp-call-1", "call_tool", fmt.Sprintf(`{"name":%q,"args":{}}`, tool)),
		mcpFinalSSE("Selesai."),
	)
	defer srv.Close()
	svc, convID, _ := newMCPToolsHarness(t, srv.URL, profile)
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "panggil tool server", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	if resolve == nil {
		return drain(t, h)
	}
	// The run waits at the checkpoint until the card is answered (TAD §15.8).
	var approvalID string
	deadline := time.After(5 * time.Second)
	for approvalID == "" {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				t.Fatal("run ended without an approval card")
			}
			if ev.Type != domain.EventApprovalRequired {
				continue
			}
			var payload domain.ApprovalPayload
			if err := json.Unmarshal(ev.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			approvalID = payload.ApprovalID
		case <-deadline:
			t.Fatal("timed out waiting for the MCP approval card")
		}
	}
	return resolve(t, svc, approvalID, h)
}

func resolveMCPApproval(decision string) func(*testing.T, *appsvc.Service, string, *appsvc.RunHandle) []domain.RunEvent {
	return func(t *testing.T, svc *appsvc.Service, approvalID string, h *appsvc.RunHandle) []domain.RunEvent {
		t.Helper()
		ctx := context.Background()
		approval, err := svc.GetApproval(ctx, approvalID)
		if err != nil {
			t.Fatal(err)
		}
		if approval.ToolID != "ping" {
			t.Fatalf("approval names tool %q, want ping", approval.ToolID)
		}
		if !strings.Contains(strings.ToLower(approval.Impact), "persetujuan") {
			t.Fatalf("approval impact does not ask for consent: %q", approval.Impact)
		}
		if _, err := svc.ResolveApproval(ctx, approvalID, decision, approval.Arguments); err != nil {
			t.Fatal(err)
		}
		return drain(t, h)
	}
}

// Seam 1: a risky MCP call goes through the existing approval card, names the
// real tool, and executes only after the user consents.
func TestSeam1MCPApprovedCallThroughApprovalCard(t *testing.T) {
	events := runMCPCall(t, "ping", "write", resolveMCPApproval(domain.ApprovalAllowOnce))
	if output, ok := toolOutput(t, events, "ping"); !ok || !strings.Contains(output, "pong") {
		t.Fatalf("approved MCP call did not execute: %+v", events)
	}
}

// Seam 1: denying the approval card stops the MCP call; no tool event reports
// an execution and the run still finishes with a user-visible denial.
func TestSeam1MCPDeniedCallStopsExecution(t *testing.T) {
	events := runMCPCall(t, "ping", "write", resolveMCPApproval(domain.ApprovalDeny))
	if _, ok := toolOutput(t, events, "ping"); ok {
		t.Fatalf("denied MCP call still executed: %+v", events)
	}
	denied := false
	for _, ev := range events {
		if ev.Type == domain.EventToolDenied {
			denied = true
		}
	}
	if !denied {
		t.Fatalf("no tool.denied event for the refused MCP call: %+v", events)
	}
}

// Seam 1: a server that never answers in time is cut off by the call timeout
// instead of freezing the run.
func TestSeam1MCPCallTimeoutFailsClosed(t *testing.T) {
	events := runMCPCall(t, "slow", "read_only", nil)
	failed, detail := false, ""
	for _, ev := range events {
		if ev.Type != domain.EventToolFailed {
			continue
		}
		p := payloadOf(t, ev)
		if p["name"] != "slow" {
			continue
		}
		failed, detail = true, fmt.Sprint(p["error"])
	}
	if !failed {
		t.Fatalf("slow MCP tool did not fail: %+v", events)
	}
	lower := strings.ToLower(detail)
	bounded := false
	for _, token := range []string{"deadline", "timeout", "timed out", "cancel", "context"} {
		if strings.Contains(lower, token) {
			bounded = true
		}
	}
	if !bounded {
		t.Fatalf("timeout error is not actionable: %q", detail)
	}
}

// Seam 1 (TAD §20): a hostile result and an output bomb are DATA. The first is
// returned verbatim without triggering instructions; the second is bounded by
// the registry cap and saved as an artifact with a short summary.
func TestSeam1MCPTreatsResultsAsDataAndCapsOutput(t *testing.T) {
	t.Run("hostile result is data", func(t *testing.T) {
		events := runMCPCall(t, "hostile", "read_only", nil)
		output, ok := toolOutput(t, events, "hostile")
		if !ok || !strings.Contains(output, hostileMCPText) {
			t.Fatalf("hostile result was not returned verbatim: %q %+v", output, events)
		}
		for _, ev := range events {
			if ev.Type == domain.EventToolDenied {
				t.Fatalf("hostile text was treated as an instruction: %+v", events)
			}
		}
	})

	t.Run("output bomb is capped", func(t *testing.T) {
		events := runMCPCall(t, "bomb", "read_only", nil)
		artifact := false
		for _, ev := range events {
			if ev.Type != domain.EventToolArtifact {
				continue
			}
			p := payloadOf(t, ev)
			if p["name"] != "bomb" {
				continue
			}
			artifact = true
			output, _ := p["output"].(string)
			if len(output) > 8192 {
				t.Fatalf("capped output is %d bytes", len(output))
			}
			if ref, _ := p["artifactRef"].(string); ref == "" {
				t.Fatalf("oversized MCP output has no artifact reference: %+v", p)
			}
		}
		if !artifact {
			t.Fatalf("output bomb was not capped into an artifact: %+v", events)
		}
	})
}
