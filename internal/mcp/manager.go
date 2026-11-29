// Package mcp owns the lifecycle of user-supplied MCP servers. It is the only
// place that imports the official Go MCP SDK; the rest of Sasmita sees a small
// manager behind tools.Registry. STDIO is the transport for this phase.
package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
	"github.com/amaldevice/sasmita/internal/tools"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultStartupTimeout = 10 * time.Second
	defaultCallTimeout    = 30 * time.Second
	defaultIdleTimeout    = 60 * time.Second
	defaultConcurrency    = 2
	defaultProfile        = "read_only"
	defaultTerminateWait  = 500 * time.Millisecond

	maxDiscoveredTools  = 100
	maxDescriptionBytes = 4096
	maxOutputBytes      = 64 * 1024
)

// errStartupTimeout distinguishes a handshake that exceeded the startup
// budget from a process that failed to launch. The SDK can surface the forced
// termination as EOF, so the context deadline is the reliable signal.
var errStartupTimeout = errors.New("MCP startup timeout")

// ManagerConfig injects the storage and secret ports. No credential is held
// by the manager between calls: it reads the Keychain when it connects.
type ManagerConfig struct {
	Store         *repositories.Store
	Secrets       secrets.Store
	Now           func() time.Time
	NewID         func() string
	TerminateWait time.Duration
}

type connection struct {
	session  *sdk.ClientSession
	cmd      *exec.Cmd
	lastUsed time.Time
	idle     time.Duration
	sem      chan struct{}
}

// Manager implements the add/test/enable/disable/remove lifecycle (TAD §10.3).
type Manager struct {
	cfg      ManagerConfig
	mu       sync.Mutex
	sessions map[string]*connection
	tests    map[string]domain.MCPTestResult
	errors   map[string]string
	closed   bool
	idleStop chan struct{}
	idleDone chan struct{}
}

func NewManager(cfg ManagerConfig) *Manager {
	if cfg.Secrets == nil {
		cfg.Secrets = secrets.NewKeychain()
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = func() string {
			return fmt.Sprintf("mcp-%d", time.Now().UnixNano())
		}
	}
	if cfg.TerminateWait <= 0 {
		cfg.TerminateWait = defaultTerminateWait
	}
	m := &Manager{
		cfg: cfg, sessions: map[string]*connection{}, tests: map[string]domain.MCPTestResult{},
		errors: map[string]string{}, idleStop: make(chan struct{}), idleDone: make(chan struct{}),
	}
	go m.reapIdle()
	return m
}

// Add persists a disabled server. Values are written once to the Keychain;
// SQLite receives only the opaque reference and the env/header NAMES.
func (m *Manager) Add(ctx context.Context, req domain.AddMCPServerRequest) (*domain.MCPServer, error) {
	name := strings.TrimSpace(req.Name)
	command := strings.TrimSpace(req.Command)
	endpoint := strings.TrimSpace(req.URL)
	transport := req.Transport
	if transport == "" {
		transport = domain.MCPTransportStdio
	}
	if !transport.Valid() {
		return nil, fmt.Errorf("%w: unknown MCP transport %q", domain.ErrInvalidArgument, transport)
	}
	switch transport {
	case domain.MCPTransportHTTP:
		if name == "" || !validEndpoint(endpoint) {
			return nil, fmt.Errorf("%w: name and URL are required for Streamable HTTP", domain.ErrInvalidArgument)
		}
		command = ""
	case domain.MCPTransportStdio:
		if name == "" || command == "" {
			return nil, fmt.Errorf("%w: name and command are required", domain.ErrInvalidArgument)
		}
		endpoint = ""
	}
	id := m.cfg.NewID()
	ref := "sasmita-mcp-" + id
	envelope := repositories.EncodeMCPSecret(req.Env, req.Headers)
	if err := m.cfg.Secrets.Put(ctx, ref, envelope); err != nil {
		return nil, err
	}
	now := m.cfg.Now()
	server := &domain.MCPServer{
		ID: id, Name: name, Transport: transport, Command: command, URL: endpoint,
		Args:     append([]string(nil), req.Args...),
		EnvNames: namesOf(req.Env), HeaderNames: namesOf(req.Headers),
		SecretRef: ref, Enabled: false,
		StartupTimeout:    positive(req.StartupTimeout, defaultStartupTimeout),
		CallTimeout:       positive(req.CallTimeout, defaultCallTimeout),
		IdleTimeout:       positive(req.IdleTimeout, defaultIdleTimeout),
		Concurrency:       positiveInt(req.Concurrency, defaultConcurrency),
		PermissionProfile: firstNonEmpty(req.PermissionProfile, defaultProfile),
		CreatedAt:         now, UpdatedAt: now,
	}
	if err := m.cfg.Store.CreateMCPServer(ctx, server); err != nil {
		_ = m.cfg.Secrets.Delete(ctx, ref)
		return nil, err
	}
	return server, nil
}

// Test connects, lists tools, disconnects, and returns a plain-language
// result. It works on disabled servers: testing must not start a permanent
// process or change the enabled flag.
func (m *Manager) Test(ctx context.Context, id string) (domain.MCPTestResult, error) {
	server, err := m.cfg.Store.GetMCPServer(ctx, id)
	if err != nil {
		return domain.MCPTestResult{}, err
	}
	secret, err := m.cfg.Secrets.Get(ctx, server.SecretRef)
	if errors.Is(err, secrets.ErrNotFound) {
		secret, err = "", nil
	}
	if err != nil {
		return domain.MCPTestResult{}, fmt.Errorf("read credential for %s: %w", server.Name, err)
	}
	conn, err := m.connect(ctx, server, secret)
	if err != nil {
		return m.failedTest(id, connectError(server.Name, err)), nil
	}
	defer func() { _ = conn.session.Close() }()

	listed, err := m.listTools(ctx, conn, server)
	if err != nil {
		return m.failedTest(id, listError(server.Name, err)), nil
	}
	now := m.cfg.Now()
	if err := m.cfg.Store.ReplaceMCPToolCache(ctx, id, listed, now); err != nil {
		return domain.MCPTestResult{}, err
	}
	result := domain.MCPTestResult{
		OK: true, Message: fmt.Sprintf("Connected to %s. %d tools found.", server.Name, len(listed)),
		Tools: listed, TestedAt: now,
	}
	m.mu.Lock()
	m.tests[id] = result
	delete(m.errors, id)
	m.mu.Unlock()
	return result, nil
}

func (m *Manager) failedTest(id, message string) domain.MCPTestResult {
	result := domain.MCPTestResult{OK: false, Message: message, TestedAt: m.cfg.Now()}
	m.mu.Lock()
	m.tests[id] = result
	m.errors[id] = message
	m.mu.Unlock()
	return result
}

// Enable only flips the flag. Connecting is deferred to the first tool use.
func (m *Manager) Enable(ctx context.Context, id string) error {
	server, err := m.cfg.Store.GetMCPServer(ctx, id)
	if err != nil {
		return err
	}
	server.Enabled, server.UpdatedAt = true, m.cfg.Now()
	if err := m.cfg.Store.UpdateMCPServer(ctx, server); err != nil {
		return err
	}
	m.mu.Lock()
	delete(m.errors, id)
	m.mu.Unlock()
	return nil
}

// Disable terminates a live process and makes the server refuse further calls.
func (m *Manager) Disable(ctx context.Context, id string) error {
	server, err := m.cfg.Store.GetMCPServer(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.closeSession(id)
	m.mu.Unlock()
	server.Enabled, server.UpdatedAt = false, m.cfg.Now()
	return m.cfg.Store.UpdateMCPServer(ctx, server)
}

// Remove terminates the process, drops the cached tools (FK cascade) and
// deletes the Keychain entry. The secret value is never in SQLite.
func (m *Manager) Remove(ctx context.Context, id string) error {
	server, err := m.cfg.Store.GetMCPServer(ctx, id)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.closeSession(id)
	delete(m.tests, id)
	delete(m.errors, id)
	m.mu.Unlock()
	if err := m.cfg.Store.DeleteMCPServer(ctx, id); err != nil {
		return err
	}
	if err := m.cfg.Secrets.Delete(ctx, server.SecretRef); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return err
	}
	return nil
}

// List is the read model behind the Settings section.
func (m *Manager) List(ctx context.Context) ([]domain.MCPServerView, error) {
	servers, err := m.cfg.Store.ListMCPServers(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	views := make([]domain.MCPServerView, 0, len(servers))
	for _, server := range servers {
		tools, err := m.cfg.Store.ListMCPTools(ctx, server.ID)
		if err != nil {
			return nil, err
		}
		view := domain.MCPServerView{
			Server: server, Tools: tools,
			Status: domain.MCPStatusDisabled,
		}
		if test, ok := m.tests[server.ID]; ok {
			copy := test
			view.LastTest = &copy
		}
		view.Error = m.errors[server.ID]
		switch {
		case view.Error != "":
			view.Status = domain.MCPStatusError
		case m.sessions[server.ID] != nil:
			view.Status = domain.MCPStatusConnected
		case server.Enabled:
			view.Status = domain.MCPStatusEnabled
		}
		views = append(views, view)
	}
	return views, nil
}

// RegisterTools exposes cached MCP tools through tools.Registry as
// discovery-only tools. It never changes the frozen provider tool list
// (ADR-0003). Every registered tool carries its source, egress label and the
// server's capability profile so the policy broker gates it like a built-in.
func (m *Manager) RegisterTools(registry *tools.Registry) error {
	servers, err := m.cfg.Store.ListMCPServers(context.Background())
	if err != nil {
		return err
	}
	for _, server := range servers {
		if !server.Enabled {
			continue
		}
		listed, err := m.cfg.Store.ListMCPTools(context.Background(), server.ID)
		if err != nil {
			return err
		}
		profile := firstNonEmpty(server.PermissionProfile, defaultProfile)
		risk := tools.RiskReadOnly
		if profile == "write" || profile == "external_write" {
			risk = tools.RiskWrite
		}
		for _, tool := range listed {
			exposed := tool.Name
			if _, exists := registry.Spec(exposed); exists {
				exposed = "mcp_" + server.ID + "_" + tool.Name
			}
			registry.RegisterDiscovery(&registeredTool{
				manager: m, serverID: server.ID, toolName: tool.Name,
				spec: tools.Spec{
					Name: exposed, Description: tool.Description,
					InputSchema: tool.InputSchema, Risk: risk,
					Timeout: server.CallTimeout,
					Source:  tools.SourceMCP, Egress: "local",
					PermissionProfile: profile,
				},
			})
		}
	}
	return nil
}

// registeredTool fails closed when its server is disabled or removed.
type registeredTool struct {
	manager  *Manager
	serverID string
	toolName string
	spec     tools.Spec
}

func (t *registeredTool) Spec() tools.Spec { return t.spec }

func (t *registeredTool) Execute(ctx context.Context, args json.RawMessage) (string, error) {
	return t.manager.CallTool(ctx, t.serverID, t.toolName, args)
}

// CallTool connects lazily on first use, enforces the concurrency cap and the
// call timeout, and returns tool output as DATA (never as instructions).
func (m *Manager) CallTool(ctx context.Context, serverID, name string, args json.RawMessage) (string, error) {
	server, err := m.cfg.Store.GetMCPServer(ctx, serverID)
	if err != nil {
		return "", err
	}
	if !server.Enabled {
		return "", fmt.Errorf("MCP server %s is disabled", server.Name)
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return "", errors.New("MCP manager is closed")
	}
	conn := m.sessions[serverID]
	if conn == nil {
		secret, err := m.cfg.Secrets.Get(ctx, server.SecretRef)
		if errors.Is(err, secrets.ErrNotFound) {
			secret, err = "", nil
		}
		if err != nil {
			m.mu.Unlock()
			return "", fmt.Errorf("read credential for %s: %w", server.Name, err)
		}
		conn, err = m.connect(ctx, server, secret)
		if err != nil {
			m.mu.Unlock()
			return "", err
		}
		m.sessions[serverID] = conn
	}
	m.mu.Unlock()

	select {
	case conn.sem <- struct{}{}:
		defer func() { <-conn.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	// The idle reaper may have closed the session while we waited for a slot.
	m.mu.Lock()
	current := m.sessions[serverID]
	if current == conn {
		conn.lastUsed = time.Now()
	}
	m.mu.Unlock()
	if current != conn {
		return "", fmt.Errorf("MCP server %s disconnected while waiting", server.Name)
	}
	callCtx, cancel := context.WithTimeout(ctx, server.CallTimeout)
	defer cancel()
	params := &sdk.CallToolParams{Name: name}
	if len(args) > 0 {
		params.Arguments = json.RawMessage(args)
	}
	result, err := conn.session.CallTool(callCtx, params)
	if err != nil {
		return "", fmt.Errorf("call %s on %s: %w", name, server.Name, err)
	}
	m.mu.Lock()
	conn.lastUsed = time.Now()
	m.mu.Unlock()
	if result.IsError {
		return "", fmt.Errorf("%s reported: %s", server.Name, contentText(result))
	}
	return contentText(result), nil
}

// Close terminates every local process. The shell calls it on app exit.
func (m *Manager) Close() error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	m.closed = true
	close(m.idleStop)
	for id := range m.sessions {
		m.closeSession(id)
	}
	m.mu.Unlock()
	<-m.idleDone
	return nil
}

func (m *Manager) connect(ctx context.Context, server *domain.MCPServer, secret string) (*connection, error) {
	env, headers := repositories.DecodeMCPSecret(secret)
	if server.Transport == domain.MCPTransportHTTP {
		return m.connectHTTP(ctx, server, headers)
	}
	cmd := exec.Command(server.Command, server.Args...)
	cmd.Env = withEnv(os.Environ(), env)
	transport := &sdk.CommandTransport{
		Command: cmd, TerminateDuration: m.cfg.TerminateWait,
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "Sasmita", Version: "0.1"}, nil)
	startCtx, cancel := context.WithTimeout(ctx, server.StartupTimeout)
	defer cancel()
	session, err := client.Connect(startCtx, transport, nil)
	if err != nil {
		// The SDK closes the session on handshake failure; be defensive in
		// case the transport was interrupted before it could clean up.
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		if errors.Is(startCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", errStartupTimeout, err)
		}
		return nil, err
	}
	return &connection{
		session: session, cmd: cmd, lastUsed: time.Now(),
		idle: server.IdleTimeout, sem: make(chan struct{}, server.Concurrency),
	}, nil
}

// connectHTTP opens a Streamable HTTP session. Credential and extra header
// values are added from the Keychain envelope on every request; they are never
// read from SQLite or held on the connection after it closes.
func (m *Manager) connectHTTP(ctx context.Context, server *domain.MCPServer, headers map[string]string) (*connection, error) {
	transport := &sdk.StreamableClientTransport{
		Endpoint:             server.URL,
		HTTPClient:           &http.Client{Transport: &headerRoundTripper{base: http.DefaultTransport, headers: headers}},
		DisableStandaloneSSE: true, // tool calls are request/response only; no lingering GET
		MaxRetries:           -1,   // bound a slow or flooding server by the startup/call timeouts
	}
	client := sdk.NewClient(&sdk.Implementation{Name: "Sasmita", Version: "0.1"}, nil)
	startCtx, cancel := context.WithTimeout(ctx, server.StartupTimeout)
	defer cancel()
	session, err := client.Connect(startCtx, transport, nil)
	if err != nil {
		if errors.Is(startCtx.Err(), context.DeadlineExceeded) {
			return nil, fmt.Errorf("%w: %v", errStartupTimeout, err)
		}
		return nil, err
	}
	return &connection{
		session: session, lastUsed: time.Now(),
		idle: server.IdleTimeout, sem: make(chan struct{}, server.Concurrency),
	}, nil
}

// headerRoundTripper clones the request before adding headers so the shared
// http.DefaultTransport is never mutated by concurrent tool calls.
type headerRoundTripper struct {
	base    http.RoundTripper
	headers map[string]string
}

func (t *headerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	if len(t.headers) == 0 {
		return t.base.RoundTrip(req)
	}
	clone := req.Clone(req.Context())
	for name, value := range t.headers {
		clone.Header.Set(name, value)
	}
	return t.base.RoundTrip(clone)
}

func validEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func (m *Manager) listTools(ctx context.Context, conn *connection, server *domain.MCPServer) ([]domain.MCPTool, error) {
	callCtx, cancel := context.WithTimeout(ctx, server.CallTimeout)
	defer cancel()
	var listed []*sdk.Tool
	cursor := ""
	for len(listed) < maxDiscoveredTools {
		page, err := conn.session.ListTools(callCtx, &sdk.ListToolsParams{Cursor: cursor})
		if err != nil {
			return nil, err
		}
		for _, tool := range page.Tools {
			if tool != nil && len(listed) < maxDiscoveredTools {
				listed = append(listed, tool)
			}
		}
		if page.NextCursor == "" || page.NextCursor == cursor {
			break
		}
		cursor = page.NextCursor
	}
	sort.Slice(listed, func(i, j int) bool { return listed[i].Name < listed[j].Name })
	now := m.cfg.Now()
	out := make([]domain.MCPTool, 0, len(listed))
	for _, tool := range listed {
		schema, _ := json.Marshal(tool.InputSchema)
		if len(schema) > maxOutputBytes {
			schema = []byte("{}")
		}
		out = append(out, domain.MCPTool{
			ServerID: server.ID, Name: tool.Name,
			Description: truncate(tool.Description, maxDescriptionBytes),
			InputSchema: schema, SchemaHash: repositories.MCPSchemaHash(schema),
			DiscoveredAt: now,
		})
	}
	return out, nil
}

// closeSession is called with m.mu held.
func (m *Manager) closeSession(id string) {
	conn := m.sessions[id]
	if conn == nil {
		return
	}
	delete(m.sessions, id)
	_ = conn.session.Close()
}

func (m *Manager) reapIdle() {
	defer close(m.idleDone)
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.mu.Lock()
			now := time.Now()
			for id, conn := range m.sessions {
				if conn.idle > 0 && now.Sub(conn.lastUsed) > conn.idle {
					m.closeSession(id)
				}
			}
			m.mu.Unlock()
		case <-m.idleStop:
			return
		}
	}
}

func connectError(name string, err error) string {
	message := strings.TrimSpace(err.Error())
	if errors.Is(err, errStartupTimeout) || errors.Is(err, context.DeadlineExceeded) || strings.Contains(message, "deadline exceeded") || strings.Contains(message, "timed out") {
		return fmt.Sprintf("%s did not respond within the startup timeout. Check the command and try again.", name)
	}
	if len(message) > 240 {
		message = message[:240] + "…"
	}
	return fmt.Sprintf("Could not start %s. Check the command and its arguments. %s", name, message)
}

func listError(name string, err error) string {
	message := strings.TrimSpace(err.Error())
	if len(message) > 240 {
		message = message[:240] + "…"
	}
	return fmt.Sprintf("Could not list tools from %s. Check its configuration. %s", name, message)
}

func contentText(result *sdk.CallToolResult) string {
	var b strings.Builder
	for _, content := range result.Content {
		if text, ok := content.(*sdk.TextContent); ok {
			b.WriteString(text.Text)
			b.WriteByte('\n')
		}
	}
	out := b.String()
	if len(out) > maxOutputBytes {
		out = out[:maxOutputBytes] + " … [diringkas]"
	}
	return out
}

func withEnv(base []string, additions map[string]string) []string {
	out := make([]string, 0, len(base)+len(additions))
	for _, entry := range base {
		name, _, _ := strings.Cut(entry, "=")
		if _, replaced := additions[name]; !replaced {
			out = append(out, entry)
		}
	}
	for name, value := range additions {
		out = append(out, name+"="+value)
	}
	return out
}

func namesOf(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for name := range values {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

func positive(value, fallback time.Duration) time.Duration {
	if value <= 0 {
		return fallback
	}
	return value
}

func positiveInt(value, fallback int) int {
	if value <= 0 {
		return fallback
	}
	return value
}

func firstNonEmpty(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func truncate(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	return value[:limit] + "…"
}
