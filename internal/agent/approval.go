package agent

import (
	"context"
	"encoding/json"
	"fmt"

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
	// ACP binding (#232).
	ProviderSessionID string
	AttemptID         string
}

type ApprovalResult struct {
	Allowed bool
	Denied  bool
	// ApprovalID is set only when this call was answered by a user decision,
	// not when policy or a grant let it through.
	ApprovalID string
	Reason     string
}

// checkpointVersion is the current agentCheckpoint format (#228). Blobs with
// any other version (including the unversioned legacy format) are treated as
// absent on restore, never misread.
const checkpointVersion = 2

// callStatus is the per-call lifecycle inside one in-flight Turn.
type callStatus string

const (
	callPending   callStatus = "pending"
	callExecuting callStatus = "executing"
	callDone      callStatus = "done"
)

// checkpointCall is one tool call of the in-flight Turn. ResultBlock is the
// complete tool_result block once the call is done.
type checkpointCall struct {
	CallID      string          `json:"callId"`
	Name        string          `json:"name,omitempty"`
	Input       json.RawMessage `json:"input,omitempty"`
	Status      callStatus      `json:"status"`
	ResultBlock json.RawMessage `json:"resultBlock,omitempty"`
}

// inFlightTurn is the single native Turn a Checkpoint holds: the complete
// assistant blocks, every call's status, and that Turn's own model usage.
type inFlightTurn struct {
	AssistantBlocks []json.RawMessage `json:"assistantBlocks"`
	Calls           []checkpointCall  `json:"calls"`
	Usage           *model.Usage      `json:"usage,omitempty"`
}

// agentCheckpoint is the versioned in-flight state (#228). It deliberately
// does NOT carry a copy of history: completed turns live in canonical
// history, which the next attempt replays from. The exact approval decision
// lives in SQLite beside it, keyed by checkpoint ID.
type agentCheckpoint struct {
	Version   int           `json:"version"`
	Turn      *inFlightTurn `json:"turn,omitempty"`
	TurnsUsed int           `json:"turnsUsed"`
	// TurnBudgetNoted records that the final-turn budget note (#231) is
	// already in canonical history, so a resumed attempt does not append or
	// announce it twice.
	TurnBudgetNoted bool `json:"turnBudgetNoted,omitempty"`
	// Revisions carries the bounded revision budget across the pause, so a
	// resume or restart cannot reset an artifact's attempts to zero (#144).
	Revisions  map[string]*artifactRevision `json:"revisions,omitempty"`
	SearchURLs map[string]bool              `json:"searchURLs,omitempty"`
}

func checkpointKey(id string) string { return "approval." + id }

func (l *loopAgent) checkpointID() string {
	if l.req.CheckpointID != "" {
		return l.req.CheckpointID
	}
	return l.req.RunID
}

// saveCheckpoint persists the in-flight state. Its error is load-bearing
// (finding 1): a caller that is about to execute a tool must not proceed when
// the executing state could not be persisted, or a restart would replay the
// call as still pending and execute it twice.
func (l *loopAgent) saveCheckpoint(ctx context.Context) error {
	store := l.engine.cfg.States
	if store == nil || l.checkpointID() == "" {
		return nil
	}
	raw, err := json.Marshal(agentCheckpoint{
		Version: checkpointVersion, Turn: l.inFlight,
		TurnsUsed: l.turnsUsed, Revisions: l.revisions,
		TurnBudgetNoted: l.budgetNoted, SearchURLs: l.searchURLs,
	})
	if err != nil {
		return fmt.Errorf("checkpoint marshal: %w", err)
	}
	if err := store.Set(ctx, checkpointKey(l.checkpointID()), raw); err != nil {
		return fmt.Errorf("checkpoint save: %w", err)
	}
	return nil
}

// markCall records a status (and, when done, the result block) for one call
// of the in-flight turn and persists the checkpoint.
func (l *loopAgent) markCall(ctx context.Context, callID string, status callStatus, resultBlock json.RawMessage) error {
	if l.inFlight == nil {
		return nil
	}
	for i := range l.inFlight.Calls {
		if l.inFlight.Calls[i].CallID == callID {
			l.inFlight.Calls[i].Status = status
			if len(resultBlock) > 0 {
				l.inFlight.Calls[i].ResultBlock = append(json.RawMessage(nil), resultBlock...)
			}
			break
		}
	}
	return l.saveCheckpoint(ctx)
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
	if json.Unmarshal(raw, &state) != nil || state.Version != checkpointVersion {
		// Legacy or unsupported format: treated as absent (#228).
		return
	}
	if len(state.Revisions) > 0 {
		l.revisions = state.Revisions
	}
	if len(state.SearchURLs) > 0 {
		l.searchURLs = state.SearchURLs
	}
	l.turnsUsed = state.TurnsUsed
	l.budgetNoted = state.TurnBudgetNoted
	l.inFlight = state.Turn
}
