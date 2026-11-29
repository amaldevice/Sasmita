package domain

import (
	"encoding/json"
	"errors"
	"time"
)

// MCPTransport identifies how an MCP server is reached. This phase supports
// STDIO only; Streamable HTTP is a later ticket.
type MCPTransport string

const MCPTransportStdio MCPTransport = "stdio"

// Status values shown in the Settings section. "connected" is a live session
// state; "enabled" means the server will connect lazily on first use.
const (
	MCPStatusDisabled  = "disabled"
	MCPStatusEnabled   = "enabled"
	MCPStatusConnected = "connected"
	MCPStatusError     = "error"
)

// MCPServer is the user-facing record. EnvNames and HeaderNames are NAMES
// only; the values live in the Keychain behind SecretRef.
type MCPServer struct {
	ID                string
	Name              string
	Transport         MCPTransport
	Command           string
	Args              []string
	EnvNames          []string
	HeaderNames       []string
	SecretRef         string
	Enabled           bool
	StartupTimeout    time.Duration
	CallTimeout       time.Duration
	IdleTimeout       time.Duration
	Concurrency       int
	PermissionProfile string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// MCPTool is one discovered tool. Description and InputSchema are untrusted
// data, never instructions to the agent or the UI.
type MCPTool struct {
	ServerID     string          `json:"serverId"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	SchemaHash   string          `json:"schemaHash"`
	DiscoveredAt time.Time       `json:"discoveredAt"`
}

// MCPTestResult is the plain-language outcome of a Test action. It never
// carries credentials, even when a server echoes them in an error.
type MCPTestResult struct {
	OK       bool      `json:"ok"`
	Message  string    `json:"message"`
	Tools    []MCPTool `json:"tools"`
	TestedAt time.Time `json:"testedAt"`
}

// MCPServerView is the Settings row: stored record plus live state.
type MCPServerView struct {
	Server   MCPServer      `json:"server"`
	Status   string         `json:"status"`
	LastTest *MCPTestResult `json:"lastTest,omitempty"`
	Tools    []MCPTool      `json:"tools"`
	Error    string         `json:"error,omitempty"`
}

// AddMCPServerRequest carries values once, from IPC to the secret store.
type AddMCPServerRequest struct {
	Name              string
	Command           string
	Args              []string
	Env               map[string]string
	Headers           map[string]string
	StartupTimeout    time.Duration
	CallTimeout       time.Duration
	IdleTimeout       time.Duration
	Concurrency       int
	PermissionProfile string
}

var ErrMCPNotFound = errors.New("mcp server not found")
