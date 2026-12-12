package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Approval is a user decision about one exact tool call. It is bound to the
// arguments hash and policy snapshot, so a changed request cannot reuse it
// (TAD §15.8). Approval is not a general permission to run a tool.
type Approval struct {
	ID             string
	RunID          string // stable checkpoint ID, also across a retry attempt
	ConversationID string
	CallID         string
	ToolID         string
	Mode           string
	ProjectID      string
	Status         string
	Decision       string
	Arguments      json.RawMessage
	ArgsHash       string
	PolicyHash     string
	Action         string
	Resource       string
	Impact         string
	Message        string
	CreatedAt      time.Time
	ResolvedAt     *time.Time
	// ACP binding (#232): reuse requires the same provider session.
	ProviderSessionID string `json:"providerSessionId,omitempty"`
	AttemptID         string `json:"attemptId,omitempty"`
}

const (
	ApprovalPending    = "pending"
	ApprovalResolved   = "resolved"
	ApprovalSuperseded = "superseded"

	ApprovalAllowOnce         = "allow_once"
	ApprovalAllowConversation = "allow_conversation"
	ApprovalAlways            = "always"
	ApprovalDeny              = "deny"
)

// ApprovalStatus and ApprovalDecision give the persisted string columns an
// explicit type. The constants above stay untyped so the existing SQLite and
// DTO call sites keep their string shape; the typed aliases below are the
// domain's state machine vocabulary.
type ApprovalStatus string

type ApprovalDecision string

const (
	ApprovalStatusPending    ApprovalStatus = ApprovalPending
	ApprovalStatusResolved   ApprovalStatus = ApprovalResolved
	ApprovalStatusSuperseded ApprovalStatus = ApprovalSuperseded

	ApprovalDecisionAllowOnce         ApprovalDecision = ApprovalAllowOnce
	ApprovalDecisionAllowConversation ApprovalDecision = ApprovalAllowConversation
	ApprovalDecisionAlways            ApprovalDecision = ApprovalAlways
	ApprovalDecisionDeny              ApprovalDecision = ApprovalDeny
)

var legalApprovalTransitions = map[ApprovalStatus]map[ApprovalStatus]bool{
	ApprovalStatusPending:    {ApprovalStatusResolved: true, ApprovalStatusSuperseded: true},
	ApprovalStatusResolved:   {},
	ApprovalStatusSuperseded: {},
}

// CanTransitionTo reports whether to is an allowed successor. Only a pending
// card may be answered or set aside; resolved and superseded are terminal. A
// resumed allow_conversation card is not overwritten: the coordinator tolerates
// the rejected supersede and opens a fresh card instead.
func (s ApprovalStatus) CanTransitionTo(to ApprovalStatus) bool {
	return legalApprovalTransitions[s][to]
}

func ValidApprovalStatus(s string) bool {
	return ApprovalStatus(s) == ApprovalStatusPending ||
		ApprovalStatus(s) == ApprovalStatusResolved ||
		ApprovalStatus(s) == ApprovalStatusSuperseded
}

func ValidDecision(s string) bool {
	switch s {
	case ApprovalAllowOnce, ApprovalAllowConversation, ApprovalAlways, ApprovalDeny:
		return true
	default:
		return false
	}
}

// PolicyGrant is the project-local result of "always allow in this project".
// A different policy snapshot invalidates it.
type PolicyGrant struct {
	ID           string
	ProjectID    string
	ToolID       string
	ResourceHash string
	PolicyHash   string
	CreatedAt    time.Time
}

var (
	ErrApprovalNotFound = errors.New("approval not found")
	ErrApprovalResolved = errors.New("approval already resolved")
	ErrApprovalStale    = errors.New("approval no longer matches the request")
	ErrInvalidDecision  = errors.New("invalid approval decision")

	// ErrIllegalApprovalTransition wraps ErrIllegalTransition so callers can
	// handle every guarded overwrite uniformly while still naming the machine.
	ErrIllegalApprovalTransition = fmt.Errorf("illegal approval transition: %w", ErrIllegalTransition)
)
