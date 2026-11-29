package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	mcpmgr "github.com/amaldevice/sasmita/internal/mcp"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// The token lives only in the swappable Keychain port. The fake server
	// refuses every request that does not carry the exact stored header value.
	mcpHTTPHeader = "Authorization"
	mcpHTTPToken  = "Bearer http-secret-token-do-not-store"
)

// newFakeMCPHTTPServer serves the Streamable HTTP transport behind an auth
// guard. observed counts requests that presented the stored header secret, so
// the test proves the Keychain value actually reached the wire.
func newFakeMCPHTTPServer(t *testing.T, observed *atomic.Int32) *httptest.Server {
	t.Helper()
	server := sdk.NewServer(&sdk.Implementation{Name: "fake-http", Version: "1.0"}, nil)
	answer := func(_ context.Context, _ *sdk.CallToolRequest) (*sdk.CallToolResult, error) {
		return &sdk.CallToolResult{Content: []sdk.Content{&sdk.TextContent{Text: "pong-http"}}}, nil
	}
	server.AddTool(&sdk.Tool{
		Name: "ping", Description: "Answers pong.", InputSchema: map[string]any{"type": "object"},
	}, answer)
	server.AddTool(&sdk.Tool{
		Name: "read_note", Description: hostileMCPText, InputSchema: map[string]any{"type": "object"},
	}, answer)

	handler := sdk.NewStreamableHTTPHandler(func(_ *http.Request) *sdk.Server { return server }, nil)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(mcpHTTPHeader) != mcpHTTPToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		observed.Add(1)
		handler.ServeHTTP(w, r)
	}))
	t.Cleanup(ts.Close)
	return ts
}

// TestSeam1MCPStreamableHTTPLifecycle drives add -> test -> enable -> call ->
// disable -> remove over Streamable HTTP. It asserts what a user and the server
// observe: tools are discovered, the Keychain secret reaches the Authorization
// header, hostile descriptions stay data, the secret never reaches SQLite, and
// a disabled server refuses calls.
func TestSeam1MCPStreamableHTTPLifecycle(t *testing.T) {
	ctx := context.Background()
	mgr, db, keyStore, _ := newMCPHarness(t)
	defer func() { _ = mgr.Close() }()

	var observed atomic.Int32
	ts := newFakeMCPHTTPServer(t, &observed)

	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "remote", Transport: domain.MCPTransportHTTP, URL: ts.URL + "/mcp",
		Headers:        map[string]string{mcpHTTPHeader: mcpHTTPToken},
		StartupTimeout: 5 * time.Second, CallTimeout: 3 * time.Second,
		IdleTimeout: 2 * time.Second, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if server.Enabled {
		t.Fatal("a newly added HTTP MCP server must stay disabled")
	}
	if server.Transport != domain.MCPTransportHTTP || server.URL != ts.URL+"/mcp" {
		t.Fatalf("server transport/url = %q/%q", server.Transport, server.URL)
	}
	if server.Command != "" {
		t.Fatalf("an HTTP server must not carry a command: %q", server.Command)
	}

	// Test connects, lists tools and disconnects — on a disabled server.
	result, err := mgr.Test(ctx, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatalf("Test failed: %s", result.Message)
	}
	var names []string
	for _, tool := range result.Tools {
		names = append(names, tool.Name)
		if tool.Name == "read_note" && tool.Description != hostileMCPText {
			t.Fatalf("hostile description was altered: %q", tool.Description)
		}
	}
	if !contains(names, "ping") || !contains(names, "read_note") {
		t.Fatalf("discovered tools = %v, want ping and read_note", names)
	}
	if observed.Load() == 0 {
		t.Fatal("fake server never saw the credential stored in the Keychain")
	}
	if stored, err := keyStore.Get(ctx, server.SecretRef); err != nil || !strings.Contains(stored, "http-secret-token-do-not-store") {
		t.Fatalf("Keychain entry = %q (err %v), want the stored header secret", stored, err)
	}

	views, err := mgr.List(ctx)
	if err != nil || len(views) != 1 {
		t.Fatalf("List = %+v (err %v)", views, err)
	}
	if views[0].Status != domain.MCPStatusDisabled || len(views[0].Tools) != 2 || views[0].LastTest == nil {
		t.Fatalf("settings view lost the disabled state or discovered tools: %+v", views[0])
	}

	// Enabling is lazy: the connection is established on first tool use.
	if err := mgr.Enable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	reg := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	if err := mgr.RegisterTools(reg); err != nil {
		t.Fatal(err)
	}
	before := observed.Load()
	out, err := reg.Execute(ctx, domainToolCall("ping", `{}`))
	if err != nil {
		t.Fatalf("calling an HTTP MCP tool through the registry: %v", err)
	}
	if !strings.Contains(out.Output, "pong-http") {
		t.Fatalf("tool output = %q, want pong-http", out.Output)
	}
	if observed.Load() <= before {
		t.Fatal("tool call did not carry the stored credential")
	}

	// Disable makes the tool fail closed without tearing down the fake server.
	if err := mgr.Disable(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := reg.Execute(ctx, domainToolCall("ping", `{}`)); err == nil {
		t.Fatal("a disabled HTTP MCP tool must refuse to run")
	}

	if err := mgr.Remove(ctx, server.ID); err != nil {
		t.Fatal(err)
	}
	views, err = mgr.List(ctx)
	if err != nil || len(views) != 0 {
		t.Fatalf("List after Remove = %+v (err %v)", views, err)
	}
	if _, ok := keyStore.values[server.SecretRef]; ok {
		t.Fatal("Remove left the HTTP credential behind")
	}
	// The raw token exists only in the Keychain port, never in SQLite.
	assertNoSecretInSQLite(t, db, "http-secret-token-do-not-store")
}

// TestSeam1MCPHTTPReportsAuthError checks that a rejected credential becomes a
// plain-language result rather than a stuck run, and seeds nothing in SQLite.
func TestSeam1MCPHTTPReportsAuthError(t *testing.T) {
	ctx := context.Background()
	mgr, db, _, _ := newMCPHarness(t)
	defer func() { _ = mgr.Close() }()

	var observed atomic.Int32
	ts := newFakeMCPHTTPServer(t, &observed)

	server, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "remote", Transport: domain.MCPTransportHTTP, URL: ts.URL + "/mcp",
		StartupTimeout: 2 * time.Second, CallTimeout: 2 * time.Second, Concurrency: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := mgr.Test(ctx, server.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.OK || !strings.Contains(result.Message, "remote") {
		t.Fatalf("actionable auth error = %+v", result)
	}
	if observed.Load() != 0 {
		t.Fatal("the fake server accepted a request without a credential")
	}
	assertNoSecretInSQLite(t, db, "http-secret-token-do-not-store")
}

// TestSeam1MCPHTTPRequiresURL keeps an HTTP server from being added without an
// endpoint: the manager fails closed with a typed argument error.
func TestSeam1MCPHTTPRequiresURL(t *testing.T) {
	ctx := context.Background()
	mgr, _, _, _ := newMCPHarness(t)
	defer func() { _ = mgr.Close() }()

	_, err := mgr.Add(ctx, domain.AddMCPServerRequest{
		Name: "remote", Transport: domain.MCPTransportHTTP,
	})
	if err == nil {
		t.Fatal("an HTTP server without a URL was accepted")
	}
}

// TestMCPSecretEnvelopeRoundTrip keeps the Keychain envelope the shared seam
// between config seeding and the HTTP transport: header names are data, values
// stay behind the secret port.
func TestMCPSecretEnvelopeRoundTrip(t *testing.T) {
	raw := repositories.EncodeMCPSecret(nil, map[string]string{mcpHTTPHeader: mcpHTTPToken})
	_, headers := repositories.DecodeMCPSecret(raw)
	if headers[mcpHTTPHeader] != mcpHTTPToken {
		t.Fatalf("envelope headers = %v", headers)
	}
}
