package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/mcp"
)

// MCP DTOs deliberately omit secret_ref: the UI never needs the Keychain
// reference, only the names of env vars and headers it should fill in.
type MCPServerDTO struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Transport         string    `json:"transport"`
	Command           string    `json:"command"`
	URL               string    `json:"url,omitempty"`
	Args              []string  `json:"args"`
	EnvNames          []string  `json:"envNames"`
	HeaderNames       []string  `json:"headerNames"`
	Enabled           bool      `json:"enabled"`
	StartupTimeoutMS  int       `json:"startupTimeoutMs"`
	CallTimeoutMS     int       `json:"callTimeoutMs"`
	IdleTimeoutMS     int       `json:"idleTimeoutMs"`
	Concurrency       int       `json:"concurrency"`
	PermissionProfile string    `json:"permissionProfile"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

type MCPToolDTO struct {
	ServerID     string          `json:"serverId"`
	Name         string          `json:"name"`
	Description  string          `json:"description"`
	InputSchema  json.RawMessage `json:"inputSchema"`
	SchemaHash   string          `json:"schemaHash"`
	DiscoveredAt time.Time       `json:"discoveredAt"`
}

type MCPTestResultDTO struct {
	OK       bool         `json:"ok"`
	Message  string       `json:"message"`
	Tools    []MCPToolDTO `json:"tools"`
	TestedAt time.Time    `json:"testedAt"`
}

type MCPServerViewDTO struct {
	Server   MCPServerDTO      `json:"server"`
	Status   string            `json:"status"`
	LastTest *MCPTestResultDTO `json:"lastTest,omitempty"`
	Tools    []MCPToolDTO      `json:"tools"`
	Error    string            `json:"error,omitempty"`
}

type AddMCPServerRequestDTO struct {
	Name              string            `json:"name"`
	Transport         string            `json:"transport,omitempty"`
	URL               string            `json:"url,omitempty"`
	Command           string            `json:"command"`
	Args              []string          `json:"args"`
	Env               map[string]string `json:"env"`
	Headers           map[string]string `json:"headers"`
	StartupTimeoutMS  int               `json:"startupTimeoutMs"`
	CallTimeoutMS     int               `json:"callTimeoutMs"`
	IdleTimeoutMS     int               `json:"idleTimeoutMs"`
	Concurrency       int               `json:"concurrency"`
	PermissionProfile string            `json:"permissionProfile"`
}

var errMCPUnavailable = errors.New("MCP servers are not configured")

// SetMCP wires the manager after the service is built. It does not change any
// existing constructor signature.
func (s *Service) SetMCP(manager *mcp.Manager) { s.mcp = manager }

func (s *Service) ListMCPServers(ctx context.Context) ([]MCPServerViewDTO, error) {
	if s.mcp == nil {
		return nil, errMCPUnavailable
	}
	views, err := s.mcp.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MCPServerViewDTO, 0, len(views))
	for _, view := range views {
		out = append(out, mcpViewDTO(view))
	}
	return out, nil
}

func (s *Service) AddMCPServer(ctx context.Context, req AddMCPServerRequestDTO) (MCPServerViewDTO, error) {
	if s.mcp == nil {
		return MCPServerViewDTO{}, errMCPUnavailable
	}
	server, err := s.mcp.Add(ctx, domain.AddMCPServerRequest{
		Name: req.Name, Transport: domain.MCPTransport(req.Transport), URL: req.URL,
		Command: req.Command, Args: req.Args, Env: req.Env, Headers: req.Headers,
		StartupTimeout: msDuration(req.StartupTimeoutMS), CallTimeout: msDuration(req.CallTimeoutMS),
		IdleTimeout: msDuration(req.IdleTimeoutMS), Concurrency: req.Concurrency,
		PermissionProfile: req.PermissionProfile,
	})
	if err != nil {
		return MCPServerViewDTO{}, err
	}
	return MCPServerViewDTO{
		Server: mcpServerDTO(*server), Status: string(domain.MCPStatusDisabled),
		Tools: []MCPToolDTO{},
	}, nil
}

func (s *Service) TestMCPServer(ctx context.Context, id string) (MCPTestResultDTO, error) {
	if s.mcp == nil {
		return MCPTestResultDTO{}, errMCPUnavailable
	}
	result, err := s.mcp.Test(ctx, id)
	if err != nil {
		return MCPTestResultDTO{}, err
	}
	out := MCPTestResultDTO{OK: result.OK, Message: result.Message, TestedAt: result.TestedAt}
	for _, tool := range result.Tools {
		out.Tools = append(out.Tools, mcpToolDTO(tool))
	}
	s.refreshMCPTools()
	return out, nil
}

func (s *Service) EnableMCPServer(ctx context.Context, id string) error {
	if s.mcp == nil {
		return errMCPUnavailable
	}
	if err := s.mcp.Enable(ctx, id); err != nil {
		return err
	}
	s.refreshMCPTools()
	return nil
}

func (s *Service) DisableMCPServer(ctx context.Context, id string) error {
	if s.mcp == nil {
		return errMCPUnavailable
	}
	if err := s.mcp.Disable(ctx, id); err != nil {
		return err
	}
	s.refreshMCPTools()
	return nil
}

func (s *Service) RemoveMCPServer(ctx context.Context, id string) error {
	if s.mcp == nil {
		return errMCPUnavailable
	}
	if err := s.mcp.Remove(ctx, id); err != nil {
		return err
	}
	s.refreshMCPTools()
	return nil
}

// refreshMCPTools publishes the enabled server set to discovery so a newly
// started conversation can use it without an app restart (#139). A failure is
// logged, never returned: the lifecycle change already persisted.
func (s *Service) refreshMCPTools() {
	if s.svc == nil {
		return
	}
	if err := s.svc.RefreshTools(); err != nil {
		log.Printf("MCP tool refresh: %v", err)
	}
}

func mcpServerDTO(server domain.MCPServer) MCPServerDTO {
	return MCPServerDTO{
		ID: server.ID, Name: server.Name, Transport: string(server.Transport),
		Command: server.Command, URL: server.URL, Args: server.Args, EnvNames: server.EnvNames,
		HeaderNames: server.HeaderNames, Enabled: server.Enabled,
		StartupTimeoutMS: int(server.StartupTimeout / time.Millisecond),
		CallTimeoutMS:    int(server.CallTimeout / time.Millisecond),
		IdleTimeoutMS:    int(server.IdleTimeout / time.Millisecond),
		Concurrency:      server.Concurrency, PermissionProfile: server.PermissionProfile,
		CreatedAt: server.CreatedAt, UpdatedAt: server.UpdatedAt,
	}
}

func mcpToolDTO(tool domain.MCPTool) MCPToolDTO {
	return MCPToolDTO{
		ServerID: tool.ServerID, Name: tool.Name, Description: tool.Description,
		InputSchema: tool.InputSchema, SchemaHash: tool.SchemaHash, DiscoveredAt: tool.DiscoveredAt,
	}
}

func mcpViewDTO(view domain.MCPServerView) MCPServerViewDTO {
	out := MCPServerViewDTO{
		Server: mcpServerDTO(view.Server), Status: string(view.Status), Error: view.Error,
		Tools: []MCPToolDTO{},
	}
	for _, tool := range view.Tools {
		out.Tools = append(out.Tools, mcpToolDTO(tool))
	}
	if view.LastTest != nil {
		result := MCPTestResultDTO{
			OK: view.LastTest.OK, Message: view.LastTest.Message, TestedAt: view.LastTest.TestedAt,
		}
		for _, tool := range view.LastTest.Tools {
			result.Tools = append(result.Tools, mcpToolDTO(tool))
		}
		out.LastTest = &result
	}
	return out
}

func msDuration(ms int) time.Duration {
	if ms <= 0 {
		return 0 // the manager applies its per-server default
	}
	return time.Duration(ms) * time.Millisecond
}
