package main

import (
	"context"

	"github.com/amaldevice/sasmita/internal/desktop"
)

// MCP settings commands. Values are forwarded to the manager once and become
// Keychain entries there; no secret is ever returned to the renderer.
func (s *shellService) ListMCPServers(ctx context.Context) ([]desktop.MCPServerViewDTO, error) {
	return s.bindings.ListMCPServers(ctx)
}

func (s *shellService) AddMCPServer(ctx context.Context, req desktop.AddMCPServerRequestDTO) (desktop.MCPServerViewDTO, error) {
	return s.bindings.AddMCPServer(ctx, req)
}

func (s *shellService) TestMCPServer(ctx context.Context, id string) (desktop.MCPTestResultDTO, error) {
	return s.bindings.TestMCPServer(ctx, id)
}

func (s *shellService) EnableMCPServer(ctx context.Context, id string) error {
	return s.bindings.EnableMCPServer(ctx, id)
}

func (s *shellService) DisableMCPServer(ctx context.Context, id string) error {
	return s.bindings.DisableMCPServer(ctx, id)
}

func (s *shellService) RemoveMCPServer(ctx context.Context, id string) error {
	return s.bindings.RemoveMCPServer(ctx, id)
}
