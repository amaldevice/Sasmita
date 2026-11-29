package main

import (
	"context"

	"github.com/amaldevice/sasmita/internal/desktop"
)

// Mode commands. Every call crosses desktop.Bindings; the shell owns no Mode
// state of its own (ADR-001, ticket #83). ListModes and EstimateSwitch are
// declared here as well as in the interface so the generated TypeScript client
// and the local bindings resolve the same MyGo methods.
func (s *shellService) ListModes(ctx context.Context) []desktop.ModeDTO {
	return s.bindings.ListModes(ctx)
}

func (s *shellService) EstimateSwitch(ctx context.Context, req desktop.SwitchEstimateRequestDTO) (desktop.SwitchEstimateDTO, error) {
	return s.bindings.EstimateSwitch(ctx, req)
}

func (s *shellService) CreateUserMode(ctx context.Context, req desktop.ModeInputDTO) (desktop.ModeDTO, error) {
	return s.bindings.CreateUserMode(ctx, req)
}

func (s *shellService) UpdateUserMode(ctx context.Context, id string, req desktop.ModeInputDTO) (desktop.ModeDTO, error) {
	return s.bindings.UpdateUserMode(ctx, id, req)
}

func (s *shellService) DuplicateUserMode(ctx context.Context, id string) (desktop.ModeDTO, error) {
	return s.bindings.DuplicateUserMode(ctx, id)
}

func (s *shellService) DeleteUserMode(ctx context.Context, id string) error {
	return s.bindings.DeleteUserMode(ctx, id)
}
