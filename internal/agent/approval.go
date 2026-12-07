package agent

import (
	"context"
	"encoding/json"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// ApprovalGate is the app-owned boundary between the agent loop and the policy
// engine. It may block until the user decides; cancellation flows in from the
// run context. No policy or provider type crosses this interface.
type ApprovalGate interface {
	Authorize(ctx context.Context, req ApprovalRequest) (ApprovalResult, error)
}

type ApprovalRequest struct {
	RunID          string
	CheckpointID   string
	ConversationID string
	CallID         string
	ToolID         string
	Mode           string
	ProjectID      string
	Arguments      json.RawMessage
	ScopeRoots     []string
	// Tool source metadata (empty for built-ins, "mcp" for MCP tools).
	Source            domain.ToolSource
	Egress            domain.Egress
	PermissionProfile domain.CapabilityProfile
	Risk              domain.ToolRisk
	// Active Mode tool set (ticket #83), forwarded to policy at call time.
	AllowedToolIDs []string
	EnforceToolset bool
	OnPending      func(*domain.Approval) error
}

type ApprovalResult struct {
	Allowed bool
	Denied  bool
	// ApprovalID is set only when this call was answered by a user decision,
	// not when policy or a grant let it through.
	ApprovalID string
	Reason     string
}

// agentCheckpoint is the minimal state needed to continue a paused turn. The
// exact approval decision lives in SQLite beside it, keyed by checkpoint ID.
type agentCheckpoint struct {
	Working []domain.Message `json:"working"`
	Usage   *model.Usage     `json:"usage,omitempty"`
	// Revisions carries the bounded revision budget across the pause, so a
	// resume or restart cannot reset an artifact's attempts to zero (#144).
	Revisions map[string]*artifactRevision `json:"revisions,omitempty"`
}

func checkpointKey(id string) string { return "approval." + id }

func (l *loopAgent) checkpointID() string {
	if l.req.CheckpointID != "" {
		return l.req.CheckpointID
	}
	return l.req.RunID
}

func (l *loopAgent) saveCheckpoint(ctx context.Context) {
	store := l.engine.cfg.States
	if store == nil || l.checkpointID() == "" {
		return
	}
	raw, err := json.Marshal(agentCheckpoint{Working: l.working, Revisions: l.revisions})
	if err != nil {
		return
	}
	_ = store.Set(ctx, checkpointKey(l.checkpointID()), raw)
}

func (l *loopAgent) restoreCheckpoint(ctx context.Context) {
	store := l.engine.cfg.States
	if store == nil || l.checkpointID() == "" {
		return
	}
	raw, ok, err := store.Get(ctx, checkpointKey(l.checkpointID()))
	if err != nil || !ok {
		return
	}
	var state agentCheckpoint
	if json.Unmarshal(raw, &state) != nil {
		return
	}
	if len(state.Working) > 0 {
		l.working = state.Working
	}
	if len(state.Revisions) > 0 {
		l.revisions = state.Revisions
	}
}
