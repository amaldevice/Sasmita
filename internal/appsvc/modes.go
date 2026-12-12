package appsvc

import (
	"context"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// UserModeInput is the editable part of a Mode. Tool IDs are references to
// built-in or MCP tools; their schemas never cross this boundary.
type UserModeInput struct {
	Name              string
	Instructions      string
	ToolIDs           []string
	SkillIDs          []string
	Workspace         string
	PermissionProfile string
	ContextPolicy     string
	// MaxTurns overrides the Mode Turn budget (#231); zero inherits the
	// default (8).
	MaxTurns int
}

func userModeLister(store *repositories.Store) modes.UserListFunc {
	if store == nil {
		return nil
	}
	return func(ctx context.Context) ([]modes.Mode, error) {
		users, err := store.ListUserModes(ctx)
		if err != nil {
			return nil, err
		}
		out := make([]modes.Mode, 0, len(users))
		for _, user := range users {
			out = append(out, userMode(user))
		}
		return out, nil
	}
}

func userMode(record domain.UserMode) modes.Mode {
	maxTurns := record.MaxTurns
	if maxTurns <= 0 {
		maxTurns = modes.DefaultMaxTurns
	}
	return modes.Mode{
		ID: record.ID, Name: record.Name, Instructions: record.Instructions,
		ToolsetIDs: append([]string(nil), record.ToolIDs...),
		SkillIDs:   append([]string(nil), record.SkillIDs...),
		Workspace:  record.Workspace, PermissionProfile: record.PermissionProfile,
		ContextPolicy: record.ContextPolicy, MaxTurns: maxTurns,
		Available: true, BuiltIn: false,
	}
}

func (s *Service) resolver() *modes.Resolver {
	if s.modeResolver == nil {
		return modes.NewResolver(nil)
	}
	return s.modeResolver
}

// selectMode is the single lookup used by runs, compaction and switch preflight:
// built-ins and persisted user Modes share one resolution path.
func (s *Service) selectMode(ctx context.Context, id string) (modes.Mode, error) {
	return s.resolver().Select(ctx, id)
}

// ListModes exposes built-ins (including "coming later") and user Modes so the
// Mode chip and the Settings editor see the same catalog.
func (s *Service) ListModes(ctx context.Context) []modes.Mode {
	return s.resolver().List(ctx)
}

// EstimateSwitch is the preflight for a model or Mode change. Both reset the
// cached prefix, so both use the same re-read warning (TAD §9.3, §10.1).
func (s *Service) EstimateSwitch(ctx context.Context, conversationID, modelRef, modeID string) (modes.SwitchEstimate, error) {
	if _, err := s.store.GetConversation(ctx, conversationID); err != nil {
		return modes.SwitchEstimate{}, err
	}
	if strings.TrimSpace(modelRef) == "" {
		modelRef = s.cfg.DefaultModel
	}
	if _, err := s.selectMode(ctx, modeID); err != nil {
		return modes.SwitchEstimate{}, err
	}
	history, err := s.store.ListMessages(ctx, conversationID, 0)
	if err != nil {
		return modes.SwitchEstimate{}, err
	}
	return modes.EstimateSwitch(history), nil
}

func normalizeUserModeInput(in UserModeInput) UserModeInput {
	in.Name = strings.TrimSpace(in.Name)
	in.Instructions = strings.TrimSpace(in.Instructions)
	in.Workspace = strings.TrimSpace(in.Workspace)
	if in.Workspace == "" {
		in.Workspace = "none"
	}
	in.PermissionProfile = strings.TrimSpace(in.PermissionProfile)
	if in.PermissionProfile == "" {
		in.PermissionProfile = "read-only"
	}
	in.ContextPolicy = strings.TrimSpace(in.ContextPolicy)
	if in.ContextPolicy == "" {
		in.ContextPolicy = "full-history"
	}
	if in.MaxTurns <= 0 {
		in.MaxTurns = modes.DefaultMaxTurns
	}
	return in
}

func validateUserModeInput(in UserModeInput) error {
	if in.Name == "" {
		return domain.ErrInvalidArgument
	}
	switch in.Workspace {
	case "none", "attached", "project":
	default:
		return domain.ErrInvalidArgument
	}
	switch in.PermissionProfile {
	case "read-only", "data-worker", "sandboxed-shell":
	default:
		return domain.ErrInvalidArgument
	}
	// The built-in catalog is read-only: a user Mode may not impersonate one,
	// neither by ID nor by its displayed name.
	for _, builtin := range modes.List() {
		if strings.EqualFold(builtin.ID, in.Name) || strings.EqualFold(builtin.Name, in.Name) {
			return modes.ErrModeReadOnly
		}
	}
	return nil
}

func (s *Service) now() time.Time {
	if s.cfg.Now != nil {
		return s.cfg.Now()
	}
	return time.Now()
}

func (s *Service) newID() string {
	if s.cfg.NewID != nil {
		return s.cfg.NewID()
	}
	return randomID()
}

func (s *Service) CreateUserMode(ctx context.Context, in UserModeInput) (modes.Mode, error) {
	in = normalizeUserModeInput(in)
	if err := validateUserModeInput(in); err != nil {
		return modes.Mode{}, err
	}
	now := s.now()
	record := domain.UserMode{
		ID: s.newID(), Name: in.Name, Instructions: in.Instructions,
		ToolIDs: in.ToolIDs, SkillIDs: in.SkillIDs,
		Workspace: in.Workspace, PermissionProfile: in.PermissionProfile,
		ContextPolicy: in.ContextPolicy, MaxTurns: in.MaxTurns, CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreateUserMode(ctx, &record); err != nil {
		return modes.Mode{}, err
	}
	return userMode(record), nil
}

func (s *Service) ListUserModes(ctx context.Context) ([]modes.Mode, error) {
	records, err := s.store.ListUserModes(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]modes.Mode, 0, len(records))
	for _, record := range records {
		out = append(out, userMode(record))
	}
	return out, nil
}

func (s *Service) getUserMode(ctx context.Context, id string) (domain.UserMode, error) {
	if isBuiltIn(id) {
		return domain.UserMode{}, modes.ErrModeReadOnly
	}
	record, err := s.store.GetUserMode(ctx, id)
	if err != nil {
		return domain.UserMode{}, err
	}
	return *record, nil
}

func isBuiltIn(id string) bool {
	for _, builtin := range modes.List() {
		if builtin.ID == id {
			return true
		}
	}
	return false
}

func (s *Service) UpdateUserMode(ctx context.Context, id string, in UserModeInput) (modes.Mode, error) {
	record, err := s.getUserMode(ctx, id)
	if err != nil {
		return modes.Mode{}, err
	}
	in = normalizeUserModeInput(in)
	if err := validateUserModeInput(in); err != nil {
		return modes.Mode{}, err
	}
	record.Name, record.Instructions = in.Name, in.Instructions
	record.ToolIDs, record.SkillIDs = in.ToolIDs, in.SkillIDs
	record.Workspace, record.PermissionProfile, record.ContextPolicy = in.Workspace, in.PermissionProfile, in.ContextPolicy
	record.MaxTurns = in.MaxTurns
	record.UpdatedAt = s.now()
	if err := s.store.UpdateUserMode(ctx, &record); err != nil {
		return modes.Mode{}, err
	}
	return userMode(record), nil
}

func (s *Service) DuplicateUserMode(ctx context.Context, id string) (modes.Mode, error) {
	record, err := s.getUserMode(ctx, id)
	if err != nil {
		return modes.Mode{}, err
	}
	now := s.now()
	copyRecord := record
	copyRecord.ID = s.newID()
	copyRecord.Name = record.Name + " copy"
	copyRecord.ToolIDs = append([]string(nil), record.ToolIDs...)
	copyRecord.SkillIDs = append([]string(nil), record.SkillIDs...)
	copyRecord.CreatedAt, copyRecord.UpdatedAt = now, now
	if err := s.store.CreateUserMode(ctx, &copyRecord); err != nil {
		return modes.Mode{}, err
	}
	return userMode(copyRecord), nil
}

func (s *Service) DeleteUserMode(ctx context.Context, id string) error {
	if isBuiltIn(id) {
		return modes.ErrModeReadOnly
	}
	return s.store.DeleteUserMode(ctx, id)
}
