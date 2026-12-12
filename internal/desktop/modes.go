package desktop

import (
	"context"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/modes"
)

// ModeDTO is the IPC projection of a Mode. A model is not part of a Mode: it
// is selected per run through StartRunRequestDTO.ModelRef. BuiltIn marks the
// read-only catalog entries; user Modes are editable in Settings.
type ModeDTO struct {
	ID                string   `json:"id"`
	Name              string   `json:"name"`
	Instructions      string   `json:"instructions"`
	ToolsetIDs        []string `json:"toolsetIds"`
	SkillIDs          []string `json:"skillIds"`
	Workspace         string   `json:"workspace"`
	PermissionProfile string   `json:"permissionProfile"`
	ContextPolicy     string   `json:"contextPolicy"`
	MaxTurns          int      `json:"maxTurns"`
	Available         bool     `json:"available"`
	Phase             int      `json:"phase"`
	BuiltIn           bool     `json:"builtIn"`
}

// ModeInputDTO carries only user-editable fields. Tool IDs are references to
// built-in or MCP tools; schemas and descriptions never cross this boundary.
type ModeInputDTO struct {
	Name              string   `json:"name"`
	Instructions      string   `json:"instructions"`
	ToolIDs           []string `json:"toolIds"`
	SkillIDs          []string `json:"skillIds"`
	Workspace         string   `json:"workspace"`
	PermissionProfile string   `json:"permissionProfile"`
	ContextPolicy     string   `json:"contextPolicy"`
	MaxTurns          int      `json:"maxTurns"`
}

type SwitchEstimateRequestDTO struct {
	ConversationID string `json:"conversationId"`
	ModelRef       string `json:"modelRef"`
	ModeID         string `json:"modeId"`
}

type SwitchEstimateDTO struct {
	EstimatedTokens int64 `json:"estimatedTokens"`
	Warn            bool  `json:"warn"`
	Estimated       bool  `json:"estimated"`
}

func (s *Service) ListModes(ctx context.Context) []ModeDTO {
	all := s.svc.ListModes(ctx)
	out := make([]ModeDTO, 0, len(all))
	for _, mode := range all {
		out = append(out, toModeDTO(mode))
	}
	return out
}

func toModeDTO(mode modes.Mode) ModeDTO {
	return ModeDTO{
		ID: mode.ID, Name: mode.Name, Instructions: mode.Instructions,
		ToolsetIDs: append([]string(nil), mode.ToolsetIDs...),
		SkillIDs:   append([]string(nil), mode.SkillIDs...),
		Workspace:  mode.Workspace, PermissionProfile: mode.PermissionProfile,
		ContextPolicy: mode.ContextPolicy, MaxTurns: mode.MaxTurns, Available: mode.Available,
		Phase: mode.Phase, BuiltIn: mode.BuiltIn,
	}
}

func (s *Service) EstimateSwitch(ctx context.Context, req SwitchEstimateRequestDTO) (SwitchEstimateDTO, error) {
	estimate, err := s.svc.EstimateSwitch(ctx, req.ConversationID, req.ModelRef, req.ModeID)
	if err != nil {
		return SwitchEstimateDTO{}, err
	}
	return SwitchEstimateDTO{
		EstimatedTokens: estimate.EstimatedTokens,
		Warn:            estimate.Warn,
		Estimated:       estimate.Estimated,
	}, nil
}

func (s *Service) CreateUserMode(ctx context.Context, req ModeInputDTO) (ModeDTO, error) {
	mode, err := s.svc.CreateUserMode(ctx, modeInput(req))
	if err != nil {
		return ModeDTO{}, err
	}
	return toModeDTO(mode), nil
}

func (s *Service) UpdateUserMode(ctx context.Context, id string, req ModeInputDTO) (ModeDTO, error) {
	mode, err := s.svc.UpdateUserMode(ctx, id, modeInput(req))
	if err != nil {
		return ModeDTO{}, err
	}
	return toModeDTO(mode), nil
}

func (s *Service) DuplicateUserMode(ctx context.Context, id string) (ModeDTO, error) {
	mode, err := s.svc.DuplicateUserMode(ctx, id)
	if err != nil {
		return ModeDTO{}, err
	}
	return toModeDTO(mode), nil
}

func (s *Service) DeleteUserMode(ctx context.Context, id string) error {
	return s.svc.DeleteUserMode(ctx, id)
}

func modeInput(req ModeInputDTO) appsvc.UserModeInput {
	return appsvc.UserModeInput{
		Name: req.Name, Instructions: req.Instructions,
		ToolIDs: req.ToolIDs, SkillIDs: req.SkillIDs,
		Workspace: req.Workspace, PermissionProfile: req.PermissionProfile,
		ContextPolicy: req.ContextPolicy, MaxTurns: req.MaxTurns,
	}
}
