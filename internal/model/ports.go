// Package model defines the application-owned provider contract (ADR-0002).
// No application service imports a provider SDK.
package model

import (
	"context"
	"encoding/json"
	"time"
)

// Message is an active-context item. Role and Content are wire-neutral.
// Blocks carries raw provider content blocks in their original byte order and
// key order; adapters replay them verbatim instead of re-serializing them.
type Message struct {
	Role    string            `json:"role"`
	Content string            `json:"content,omitempty"`
	Blocks  []json.RawMessage `json:"blocks,omitempty"`
}

// ToolDefinition is a provider-neutral tool schema. Adapters own the wire
// mapping; no provider SDK type crosses this boundary (ADR-0002).
type ToolDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

// ToolCall is a provider-neutral tool invocation emitted during a stream.
type ToolCall struct {
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
	// ACP observation binding (#232): external identity + provider-guaranteed
	// ordering. Seq is meaningful only when HasSeq; dedupe is allowed only
	// when SeqGuaranteed.
	ProviderSessionID string    `json:"providerSessionId,omitempty"`
	AttemptID         string    `json:"attemptId,omitempty"`
	Seq               int64     `json:"seq,omitempty"`
	HasSeq            bool      `json:"hasSeq,omitempty"`
	SeqGuaranteed     bool      `json:"seqGuaranteed,omitempty"`
	Cursor            string    `json:"cursor,omitempty"`
	ContinuationRef   string    `json:"continuationRef,omitempty"`
	Outcome           string    `json:"outcome,omitempty"`
	ObservedAt        time.Time `json:"observedAt,omitempty"`
}

// StreamRequest is the normalized request passed to any provider adapter.
// PromptCacheKey is the pinned session key for prompt caching. Tools are
// optional and frozen for a conversation (ADR-0001).
type StreamRequest struct {
	Model          string
	Messages       []Message
	Tools          []ToolDefinition
	PromptCacheKey string
	ConversationID string
	RunID          string
	// WorkDir scopes external agent execution to an existing directory. Empty
	// means the adapter falls back to an isolated temporary scratch directory
	// (never the process working directory or an attached file path).
	WorkDir string
	// Media resolves image parts of canonical history to stored bytes. It is
	// carried with the request so adapters stay the only wire encoder.
	Media MediaSource
	// ApprovalBroker bridges synchronous external-agent permission requests
	// (Omniflow-ACP session/request_permission over acp-stdio) to Sasmita's
	// approval coordinator. It is provider-neutral: the adapter maps the
	// verdict to its wire decision. Nil denies every request (fail closed).
	ApprovalBroker ApprovalBroker
	// Continuation, when set, asks the provider to resume its own agent
	// state instead of replaying the transcript (#232). Nil = fresh stream.
	Continuation *ACPContinuationRequest
}

// ACPContinuationRequest is the opaque proof bundle for one ACP continuation
// attempt. A session ID alone never populates a valid continuation.
type ACPContinuationRequest struct {
	ProviderSessionID string `json:"providerSessionId"`
	ContinuationRef   string `json:"continuationRef"`
	Cursor            string `json:"cursor,omitempty"`
	AttemptID         string `json:"attemptId,omitempty"`
}

// ACPContinuationGuarantee is the explicit provider contract (#232): every
// field must hold before Sasmita may resume an ACP run. A transport reconnect
// or a bare session ID satisfies none of it by itself.
type ACPContinuationGuarantee struct {
	StableContinuationIdentity bool `json:"stableContinuationIdentity"`
	CursorToken                bool `json:"cursorToken"`
	RestoresAgentAndToolState  bool `json:"restoresAgentAndToolState"`
	TerminalStatusConfirmation bool `json:"terminalStatusConfirmation"`
}

func (g ACPContinuationGuarantee) Valid() bool {
	return g.StableContinuationIdentity && g.CursorToken &&
		g.RestoresAgentAndToolState && g.TerminalStatusConfirmation
}

// ACPContinuationProvider is implemented by adapters that can prove native
// continuation. Absent or invalid guarantee means: no resume, no replay.
type ACPContinuationProvider interface {
	ACPContinuationGuarantee() ACPContinuationGuarantee
}

// ToolApprovalRequest is one external-agent tool step asking for permission.
// ToolID carries the "acp:" prefix (e.g. "acp:shell") so policy and the
// approval card route it without consulting Sasmita's built-in tool registry.
type ToolApprovalRequest struct {
	CallID    string
	ToolID    string
	Arguments json.RawMessage
	// ACP binding (#232): the session/attempt that asked, so a decision can
	// only be reused for that same external call.
	ProviderSessionID string
	AttemptID         string
}

// ApprovalVerdict is the broker's neutral answer to a permission request.
// Only an explicit allow proceeds, and only once; anything else denies.
type ApprovalVerdict struct {
	Allowed bool
	Reason  string
}

// ApprovalAllowOnce grants the single tool call on the card. ApprovalDeny
// refuses it. There is no always/grant verdict: ACP tools never receive a
// Project grant in v1.
func ApprovalAllowOnce() ApprovalVerdict { return ApprovalVerdict{Allowed: true} }
func ApprovalDeny(reason string) ApprovalVerdict {
	return ApprovalVerdict{Reason: reason}
}

// ApprovalBroker answers synchronous external-agent permission requests. The
// implementation captures Sasmita's run context at construction and passes
// that run context (never the transport's context.Background()) to the
// approval coordinator, so cancelling a run unblocks the transport readLoop
// instead of deadlocking it.
type ApprovalBroker interface {
	RequestApproval(ctx context.Context, req ToolApprovalRequest) ApprovalVerdict
}

type StreamEventKind uint8

const (
	EventTextDelta StreamEventKind = iota + 1
	EventUsage
	EventToolUse
	EventContentBlocks
	// EventReasoningDelta is a thinking/reasoning chunk that is display-only.
	// It is never part of the final answer and never replayed as text.
	EventReasoningDelta
	// EventToolObserved is an external-agent (ACP) tool step the user must see
	// on the timeline. The agent loop surfaces it as an executed signal
	// without running Sasmita's built-in tool dispatcher.
	EventToolObserved
)

// StreamEvent is a normalized provider event. Errors are returned from Stream.
type StreamEvent struct {
	Kind              StreamEventKind
	ProviderSessionID string
	AttemptID         string
	ContinuationRef   string
	// Text is the delta for EventTextDelta and EventReasoningDelta.
	Text     string
	Usage    *Usage
	ToolCall *ToolCall
	// ContentBlocks is emitted once at the end of a turn with the assistant's
	// raw content blocks, including thinking and signatures.
	ContentBlocks []json.RawMessage
}

// Usage holds provider-reported token counts.
type Usage struct {
	ProviderID       string
	ModelID          string
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	UncachedTokens   int64
	Estimated        bool
}

// ModelProvider is implemented only by adapters in internal/model/adapters.
type ModelProvider interface {
	Name() string
	Stream(ctx context.Context, req StreamRequest, emit func(StreamEvent)) error
}

// ProviderKindAware lets the application service detect which wire format a
// configured adapter speaks. It is optional so test doubles and future
// providers are not forced to declare one; an undeclared kind keeps every
// stored content block (the pre-switch behaviour).
type ProviderKindAware interface {
	ProviderKind() string
}
