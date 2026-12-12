package domain

import (
	"encoding/json"
	"errors"
	"time"
)

// ErrACPNotContinuable: an ACP run without a proven native continuation must
// stay interrupted — no Turn replay, no Continue (#232).
var ErrACPNotContinuable = errors.New("acp run has no proven native continuation")

const (
	// ACPOutcomeUnknown: Sasmita observed an external tool step but cannot
	// prove its result. No synthetic native tool_result is ever created.
	ACPOutcomeUnknown    = "outcome_unknown"
	ACPStreamRunning     = "running"
	ACPStreamInterrupted = "interrupted"
	ACPStreamCompleted   = "completed"
	ACPStreamFailed      = "failed"
)

// ACPObservation is one auditable external-agent tool step, bound to its
// provider session and attempt (#232). Raw ACP events are never replayed as
// native tool calls/results.
type ACPObservation struct {
	ProviderSessionID string          `json:"providerSessionId"`
	AttemptID         string          `json:"attemptId,omitempty"`
	ExternalCallID    string          `json:"externalCallId,omitempty"`
	ToolID            string          `json:"toolId,omitempty"`
	Arguments         json.RawMessage `json:"arguments,omitempty"`
	ObservedAt        time.Time       `json:"observedAt"`
	Outcome           string          `json:"outcome"`
	// Seq/Cursor ordering. Seq is only authoritative when SeqGuaranteed.
	Seq           *int64 `json:"seq,omitempty"`
	Cursor        string `json:"cursor,omitempty"`
	SeqGuaranteed bool   `json:"seqGuaranteed,omitempty"`
	Stale         bool   `json:"stale,omitempty"`
}

// ACPCheckpoint is the ACP-native checkpoint (#232), stored separately from
// the native in-flight Turn checkpoint. Native call statuses are not imposed.
type ACPCheckpoint struct {
	Version           int              `json:"version"`
	RunID             string           `json:"runId"` // root run
	ProviderSessionID string           `json:"providerSessionId,omitempty"`
	AttemptID         string           `json:"attemptId,omitempty"` // current attempt
	Attempts          []string         `json:"attempts,omitempty"`  // append-only, distinct per attempt
	LastSeq           *int64           `json:"lastSeq,omitempty"`
	LastCursor        string           `json:"lastCursor,omitempty"`
	StreamStatus      string           `json:"streamStatus"`
	PendingApprovalID string           `json:"pendingApprovalId,omitempty"`
	ContinuationRef   string           `json:"continuationRef,omitempty"`
	Observations      []ACPObservation `json:"observations,omitempty"`
	UpdatedAt         time.Time        `json:"updatedAt,omitempty"`
}

const ACPCheckpointVersion = 1

func ACPCheckpointKey(rootRunID string) string { return "acp." + rootRunID }

// ACPUncertaintyNote is the concise context note a new Run receives after an
// unresumable ACP turn (#232). Raw ACP events are not replayed.
const ACPUncertaintyNote = "[Previous ACP attempt was interrupted before its outcome could be confirmed. An external tool operation may or may not have completed (outcome_unknown); do not assume it succeeded or failed, and verify current state before repeating any side effect.]"
