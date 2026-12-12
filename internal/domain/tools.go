package domain

import (
	"encoding/json"
	"time"
)

// Tool events extend the versioned RunEvent stream. The policy engine pauses
// on a proposal; these events describe what was proposed, executed or denied.
const (
	EventToolProposed = "tool.proposed"
	EventToolExecuted = "tool.executed"
	EventToolArtifact = "tool.artifact"
	EventToolFailed   = "tool.failed"
	EventToolDenied   = "tool.denied"
)

// UI block events extend the same versioned RunEvent stream (TAD §12A.7). A
// block carries its validated spec; a state event carries only a small,
// user-committed patch. Neither ever contains model-generated code.
const (
	EventUIBlock = "ui.block"
	EventUIState = "ui.state"
)

// AgentSignalKind identifies a normalized agent-runtime signal. No provider
// SDK type is visible at this boundary.
type AgentSignalKind string

const (
	AgentTextDelta        AgentSignalKind = "text_delta"
	AgentReasoningDelta   AgentSignalKind = "reasoning_delta"
	AgentUsage            AgentSignalKind = "usage"
	AgentToolProposed     AgentSignalKind = "tool_proposed"
	AgentToolExecuted     AgentSignalKind = "tool_executed"
	AgentToolArtifact     AgentSignalKind = "tool_artifact"
	AgentToolFailed       AgentSignalKind = "tool_failed"
	AgentToolDenied       AgentSignalKind = "tool_denied"
	AgentApprovalRequired AgentSignalKind = "approval_required"
	// AgentApprovalResolved marks the end of a wait the user answered. It is
	// emitted by the resumed run before the authorized tool executes, so the
	// awaiting_approval -> running transition has a single owner.
	AgentApprovalResolved AgentSignalKind = "approval_resolved"
	AgentToolPair         AgentSignalKind = "tool_pair"
	AgentUIBlock          AgentSignalKind = "ui_block"
	// AgentTurnBudgetReached marks the final Turn of a run whose Mode Turn
	// budget (#231) is exhausted; the caller emits run.turn_budget_reached.
	AgentTurnBudgetReached AgentSignalKind = "turn_budget_reached"
	// AgentContextNote carries one append-only canonical user message (a
	// context_note part) the caller must persist (#231 budget note).
	AgentContextNote AgentSignalKind = "context_note"
)

// UIBlockSignal is the app-owned shape of a validated render_ui outcome. The
// spec is host-side JSON; Reason is set instead when validation failed closed.
type UIBlockSignal struct {
	BlockID string
	Spec    json.RawMessage
	Reason  string
}

// AgentSignal is one observable step of an agent run. Text and usage signals
// feed the coalesced answer; tool signals carry both UI detail and the raw
// blocks that must be appended to canonical history.
type AgentSignal struct {
	Kind     AgentSignalKind
	Text     string
	Usage    *Usage
	Tool     ToolActivity
	Approval *Approval
	UI       *UIBlockSignal
	// ArtifactRejection is set once, when the bounded revision loop is exhausted.
	ArtifactRejection *ArtifactRejectionSignal
	// Message is set for AgentContextNote: the canonical user message to store.
	Message *Message
	// MaxTurns is set for AgentTurnBudgetReached: the exhausted Mode budget.
	MaxTurns int
}

// ToolActivity is the provider-neutral description of one tool step.
// Executed distinguishes a proposal (policy has not allowed it yet) from an
// executed call; the policy engine consumes that distinction in #23.
type ToolActivity struct {
	CallID          string
	Name            string
	Risk            string
	Input           json.RawMessage
	Output          string
	Egress          string
	Summary         string
	ArtifactID      string
	ArtifactRef     string
	Truncated       bool
	Executed        bool
	DurationMS      int64
	Error           string
	AssistantBlocks []json.RawMessage
	ResultBlocks    []json.RawMessage
	// Usage is the model usage of the single Turn that produced this tool
	// pair (#228). It is recorded once, in the same transaction as the pair.
	Usage *Usage
	// ACP observation binding (#232).
	ProviderSessionID string    `json:"providerSessionId,omitempty"`
	AttemptID         string    `json:"attemptId,omitempty"`
	Outcome           string    `json:"outcome,omitempty"`
	ObservedAt        time.Time `json:"observedAt,omitempty"`
	Seq               *int64    `json:"seq,omitempty"`
	Stale             bool      `json:"stale,omitempty"`
}

// ToolPayload is carried by every tool.* RunEvent (TAD §14.2 envelope).
type ToolPayload struct {
	Envelope
	CallID      string          `json:"callId,omitempty"`
	Name        string          `json:"name"`
	Risk        string          `json:"risk,omitempty"`
	Input       json.RawMessage `json:"input,omitempty"`
	Output      string          `json:"output,omitempty"`
	Egress      string          `json:"egress,omitempty"`
	Summary     string          `json:"summary,omitempty"`
	ArtifactRef string          `json:"artifactRef,omitempty"`
	Truncated   bool            `json:"truncated,omitempty"`
	Executed    bool            `json:"executed"`
	DurationMS  int64           `json:"durationMs,omitempty"`
	Status      string          `json:"status,omitempty"`
	Error       string          `json:"error,omitempty"`
	// ACP observation binding (#232); stale events stay auditable here
	// without having changed active run state.
	ProviderSessionID string    `json:"providerSessionId,omitempty"`
	AttemptID         string    `json:"attemptId,omitempty"`
	Outcome           string    `json:"outcome,omitempty"`
	ObservedAt        time.Time `json:"observedAt,omitempty"`
	Seq               *int64    `json:"seq,omitempty"`
	Stale             bool      `json:"stale,omitempty"`
}
