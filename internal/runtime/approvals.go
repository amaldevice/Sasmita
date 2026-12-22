package runtime

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/policy"
)

// ApprovalStore is the SQLite-backed seam used by the coordinator. It contains
// no provider or shell dependency.
type ApprovalStore interface {
	CreateApproval(ctx context.Context, a *domain.Approval) error
	GetApproval(ctx context.Context, id string) (*domain.Approval, error)
	FindApproval(ctx context.Context, runID, callID, argsHash, policyHash string) (*domain.Approval, error)
	// ResolveApprovalWithGrant persists the decision and, for "always", its
	// project grant atomically: the grant exists only if the decision committed
	// (#274). grant is nil for every other decision.
	ResolveApprovalWithGrant(ctx context.Context, id, decision string, at time.Time, grant *domain.PolicyGrant) error
	SupersedeApproval(ctx context.Context, id string) error
	HasGrant(ctx context.Context, projectID, toolID, resourceHash, policyHash string) (bool, error)
}

// pendingApprovalFinder is an optional ApprovalStore capability (#229): the
// newest still-pending card for one call, whatever binding it was created
// under. Stores without it keep the legacy create-a-duplicate behavior.
type pendingApprovalFinder interface {
	FindPendingApprovalByCall(ctx context.Context, runID, callID string) (*domain.Approval, error)
}

// ApprovalRequest is one proposed tool call as seen by the approval gate. Args
// are the exact bytes from the model; the gate never rewrites them.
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
	// Active Mode tool-set enforcement is applied at every call (ticket #83).
	AllowedToolIDs []string
	EnforceToolset bool
	OnPending      func(*domain.Approval) error
	// ACP binding (#232): external session/attempt that made the call.
	ProviderSessionID string
	AttemptID         string
}

// ApprovalResult is what the agent loop needs: proceed, skip with a denial, or
// (internally) wait for the user. It carries no policy or desktop type.
type ApprovalResult struct {
	Allowed    bool
	Denied     bool
	ApprovalID string
	Reason     string
}

// conversationAllowance is the process-local web search bypass. It is keyed by
// conversation and carries the exact policy snapshot and provider chain that
// created it, so a redeploy, chain change or explicit clear revokes it.
type conversationAllowance struct {
	PolicyHash string
	ChainHash  string
}

// ApprovalCoordinator binds an approval to exact arguments and a policy
// snapshot, blocks the run while it waits, and resolves decisions. Waiters are
// process-local; decisions and checkpoints are not (TAD §15.8, §14.3).
type ApprovalCoordinator struct {
	store   ApprovalStore
	engine  *policy.Engine
	mu      sync.Mutex
	waiters map[string]chan ApprovalResult
	// conversationAllow remembers "Allow for this conversation" for web search.
	conversationAllow map[string]conversationAllowance
	// webSearchChainHash invalidates project grants when the chain changes.
	webSearchChainHash func() string
	now                func() time.Time
	newID              func() string
}

func NewApprovalCoordinator(store ApprovalStore, engine *policy.Engine) *ApprovalCoordinator {
	if engine == nil {
		engine = policy.New()
	}
	return &ApprovalCoordinator{
		store: store, engine: engine, waiters: make(map[string]chan ApprovalResult),
		conversationAllow: make(map[string]conversationAllowance), now: time.Now, newID: randomApprovalID,
	}
}

// SetWebSearchChainHash wires the current provider-chain identity into grant
// validation. A chain change makes old web search grants stale.
func (c *ApprovalCoordinator) SetWebSearchChainHash(fn func() string) { c.webSearchChainHash = fn }

// HasWaiter reports whether a live goroutine is currently blocked on this
// approval in this process. After a restart there is none: the decision is
// recorded, but nothing wakes until the run is resumed (#230).
func (c *ApprovalCoordinator) HasWaiter(approvalID string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.waiters[approvalID] != nil
}

// ClearConversationAllowance is the explicit invalidation for a deleted or
// restarted conversation. A process-local allowance must never outlive it.
func (c *ApprovalCoordinator) ClearConversationAllowance(conversationID string) {
	c.mu.Lock()
	delete(c.conversationAllow, conversationID)
	c.mu.Unlock()
}

// Authorize evaluates policy and, if needed, waits for a user decision. A
// previously resolved decision is reused by a resumed attempt without asking
// again; a stale pending approval is superseded and re-requested.
func (c *ApprovalCoordinator) Authorize(ctx context.Context, req ApprovalRequest) (ApprovalResult, error) {
	checkpointID := req.CheckpointID
	if checkpointID == "" {
		checkpointID = req.RunID
	}
	argsHash := policy.HashArguments(req.Arguments)
	snapshot := c.engine.Snapshot()
	if req.ToolID == "websearch" {
		scope := c.conversationScope(snapshot.Hash)
		c.mu.Lock()
		allowed := c.conversationAllow[req.ConversationID] == scope && scope.PolicyHash != ""
		c.mu.Unlock()
		if allowed {
			return ApprovalResult{Allowed: true}, nil
		}
	}
	resourceHash := hashString(resourceOf(req.ToolID, req.Arguments))
	if req.ToolID == "websearch" {
		resourceHash = c.webSearchGrantHash(resourceOf(req.ToolID, req.Arguments))
	}
	grant, err := c.store.HasGrant(ctx, req.ProjectID, req.ToolID, resourceHash, snapshot.Hash)
	if err != nil {
		return ApprovalResult{}, err
	}
	decision := c.engine.Evaluate(policy.Request{
		ToolID: req.ToolID, Arguments: req.Arguments,
		Mode: policy.Mode(req.Mode), Scope: policy.Scope{ProjectID: req.ProjectID, Roots: req.ScopeRoots},
		Source: req.Source, Egress: req.Egress,
		PermissionProfile: req.PermissionProfile, Risk: req.Risk,
		AllowedToolIDs: req.AllowedToolIDs, EnforceToolset: req.EnforceToolset,
	}, grant)
	switch decision.Outcome {
	case policy.Allow:
		return ApprovalResult{Allowed: true}, nil
	case policy.Deny:
		return ApprovalResult{Denied: true, Reason: decision.Reason}, nil
	}

	existing, err := c.store.FindApproval(ctx, checkpointID, req.CallID, argsHash, snapshot.Hash)
	if err != nil && !errors.Is(err, domain.ErrApprovalNotFound) {
		return ApprovalResult{}, err
	}
	// ACP reuse proof (#232): same provider session, external call ID and
	// tool, exact args and policy (the last three via FindApproval's key).
	// Anything else can never execute under the old decision — retire a
	// pending card and fall through to a fresh one.
	if err == nil && string(req.Source) == "acp" {
		if existing.ToolID != req.ToolID || existing.ProviderSessionID == "" || existing.ProviderSessionID != req.ProviderSessionID {
			if existing.Status == domain.ApprovalPending {
				if serr := c.store.SupersedeApproval(ctx, existing.ID); serr != nil && !errors.Is(serr, domain.ErrIllegalTransition) {
					return ApprovalResult{}, serr
				}
			}
			existing, err = nil, domain.ErrApprovalNotFound
		}
	}
	if err == nil {
		switch existing.Status {
		case domain.ApprovalResolved:
			if existing.Decision == domain.ApprovalAllowConversation {
				// The allowance was process-local and is gone after a restart.
				// Do not deny the resumed call silently: ask on a fresh card.
				// Resolved is terminal, so a rejected supersede is expected;
				// other errors still fail closed.
				if err := c.store.SupersedeApproval(ctx, existing.ID); err != nil &&
					!errors.Is(err, domain.ErrIllegalTransition) {
					return ApprovalResult{}, err
				}
				break
			}
			return decisionResult(existing.Decision, existing.ID, decision.Reason), nil
		case domain.ApprovalPending:
			return c.wait(ctx, existing, decision.Reason)
		default:
			if err := c.store.SupersedeApproval(ctx, existing.ID); err != nil &&
				!errors.Is(err, domain.ErrIllegalTransition) {
				return ApprovalResult{}, err
			}
		}
	}

	// The exact-binding lookup missed. A card still pending for this call
	// under a stale policy snapshot (or stale arguments) is set aside before
	// the fresh card opens, so it can never hydrate a stale decision (#229).
	if finder, ok := c.store.(pendingApprovalFinder); ok {
		stale, ferr := finder.FindPendingApprovalByCall(ctx, checkpointID, req.CallID)
		if ferr != nil && !errors.Is(ferr, domain.ErrApprovalNotFound) {
			return ApprovalResult{}, ferr
		}
		if ferr == nil && stale != nil {
			if err := c.store.SupersedeApproval(ctx, stale.ID); err != nil &&
				!errors.Is(err, domain.ErrIllegalTransition) {
				return ApprovalResult{}, err
			}
		}
	}

	a := &domain.Approval{
		ID: c.newID(), RunID: checkpointID, ConversationID: req.ConversationID,
		CallID: req.CallID, ToolID: req.ToolID, Mode: req.Mode, ProjectID: req.ProjectID,
		Status: domain.ApprovalPending, Arguments: append(json.RawMessage(nil), req.Arguments...),
		ArgsHash: argsHash, PolicyHash: snapshot.Hash,
		Action: decision.Action, Resource: decision.Resource, Impact: decision.Impact,
		Message: fmt.Sprintf("%s — %s", decision.Action, decision.Impact), CreatedAt: c.now(),
		ProviderSessionID: req.ProviderSessionID, AttemptID: req.AttemptID,
	}
	if err := c.store.CreateApproval(ctx, a); err != nil {
		return ApprovalResult{}, err
	}
	if req.OnPending != nil {
		if err := req.OnPending(a); err != nil {
			return ApprovalResult{}, err
		}
	}
	return c.wait(ctx, a, decision.Reason)
}

// canResolve is the one binding check used before a decision is persisted. The
// caller must echo the exact arguments shown on the card, the stored bytes must
// still hash to that binding, and the policy snapshot must be unchanged.
func (c *ApprovalCoordinator) canResolve(a *domain.Approval, decision string, arguments json.RawMessage) error {
	if !domain.ValidDecision(decision) {
		return domain.ErrInvalidDecision
	}
	if a.Status != domain.ApprovalPending {
		return domain.ErrApprovalResolved
	}
	if len(arguments) == 0 || policy.HashArguments(arguments) != a.ArgsHash {
		return domain.ErrApprovalStale
	}
	if policy.HashArguments(a.Arguments) != a.ArgsHash {
		return domain.ErrApprovalStale
	}
	if c.engine.Snapshot().Hash != a.PolicyHash {
		return domain.ErrApprovalStale
	}
	return nil
}

// Resolve verifies the binding before persisting a decision: a changed or empty
// echo, stale stored bytes or a new policy snapshot all fail closed (TAD §15.8).
func (c *ApprovalCoordinator) Resolve(ctx context.Context, approvalID, decision string, arguments json.RawMessage) error {
	a, err := c.store.GetApproval(ctx, approvalID)
	if err != nil {
		return err
	}
	if err := c.canResolve(a, decision, arguments); err != nil {
		return err
	}
	// Key the grant exactly the way Authorize looks it up. The card's
	// Resource is display text (e.g. "artifact baru" for a nameless
	// write_artifact); resourceOf is the stable identifier shared with the
	// HasGrant query, so an always decision cannot be stored under a key
	// the next evaluation never asks for. The grant is only prepared here;
	// it is persisted in the same transaction as the decision below, so a
	// rejected decision can never leave an orphan grant behind (#274).
	var grant *domain.PolicyGrant
	if decision == domain.ApprovalAlways {
		resourceHash := hashString(resourceOf(a.ToolID, a.Arguments))
		if a.ToolID == "websearch" {
			resourceHash = c.webSearchGrantHash(a.ToolID)
		}
		grant = &domain.PolicyGrant{
			ID: c.newID(), ProjectID: a.ProjectID, ToolID: a.ToolID,
			ResourceHash: resourceHash, PolicyHash: a.PolicyHash, CreatedAt: c.now(),
		}
	}
	now := c.now()
	if err := c.store.ResolveApprovalWithGrant(ctx, approvalID, decision, now, grant); err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrIllegalApprovalTransition) ||
			errors.Is(err, domain.ErrApprovalResolved) || errors.Is(err, domain.ErrApprovalNotFound) {
			return domain.ErrApprovalResolved
		}
		return err
	}
	// The conversation allowance is process-local and only activated once the
	// decision is durably recorded (#274): a rejected decision must not let
	// the next websearch call bypass approval.
	if decision == domain.ApprovalAllowConversation && a.ToolID == "websearch" && a.ConversationID != "" {
		scope := c.conversationScope(a.PolicyHash)
		c.mu.Lock()
		c.conversationAllow[a.ConversationID] = scope
		c.mu.Unlock()
	}
	c.mu.Lock()
	ch := c.waiters[approvalID]
	if ch != nil {
		delete(c.waiters, approvalID)
	}
	c.mu.Unlock()
	if ch != nil {
		select {
		case ch <- decisionResult(decision, approvalID, ""):
		default:
		}
	}
	return nil
}

func (c *ApprovalCoordinator) wait(ctx context.Context, a *domain.Approval, reason string) (ApprovalResult, error) {
	ch := make(chan ApprovalResult, 1)
	c.mu.Lock()
	if existing := c.waiters[a.ID]; existing != nil {
		c.mu.Unlock()
		select {
		case result := <-existing:
			if result.Reason == "" {
				result.Reason = reason
			}
			return result, nil
		case <-ctx.Done():
			return ApprovalResult{}, ctx.Err()
		}
	}
	c.waiters[a.ID] = ch
	// Re-check the persisted status under the same lock: a decision may have
	// landed between Authorize's lookup and waiter registration. Its wake-up
	// can only reach a registered waiter, so we must not block a settled card.
	current, getErr := c.store.GetApproval(ctx, a.ID)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		if c.waiters[a.ID] == ch {
			delete(c.waiters, a.ID)
		}
		c.mu.Unlock()
	}()
	if getErr == nil {
		switch current.Status {
		case domain.ApprovalResolved:
			return decisionResult(current.Decision, current.ID, reason), nil
		case domain.ApprovalSuperseded:
			return ApprovalResult{Denied: true, ApprovalID: current.ID, Reason: "approval was superseded"}, nil
		}
	}
	select {
	case result := <-ch:
		if result.Reason == "" {
			result.Reason = reason
		}
		return result, nil
	case <-ctx.Done():
		return ApprovalResult{}, ctx.Err()
	}
}

func decisionResult(decision, approvalID, reason string) ApprovalResult {
	switch decision {
	// "Allow for this conversation" grants the call on the card as well as the
	// rest of the conversation; the allowance itself is stored by Resolve.
	case domain.ApprovalAllowOnce, domain.ApprovalAllowConversation, domain.ApprovalAlways:
		return ApprovalResult{Allowed: true, ApprovalID: approvalID, Reason: reason}
	default:
		return ApprovalResult{Denied: true, ApprovalID: approvalID, Reason: reason}
	}
}

func hashString(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// resourceOf extracts the affected resource for the project grant. It is the
// same field shown on the card, so a grant cannot silently widen to another
// file under the same tool ID.
func resourceOf(toolID string, args json.RawMessage) string {
	var fields struct {
		Path      string `json:"path"`
		Name      string `json:"name"`
		Command   string `json:"command"`
		Overwrite bool   `json:"overwrite"`
	}
	_ = json.Unmarshal(args, &fields)
	switch {
	case fields.Path != "":
		return fields.Path
	case fields.Name != "":
		return fields.Name
	case fields.Command != "":
		return fields.Command
	default:
		return toolID
	}
}

// conversationScope ties a process-local conversation allowance to the policy
// snapshot and provider chain that created it. A redeploy or chain change
// invalidates the allowance instead of silently carrying it forward.
func (c *ApprovalCoordinator) conversationScope(policyHash string) conversationAllowance {
	scope := conversationAllowance{PolicyHash: policyHash}
	if c.webSearchChainHash != nil {
		scope.ChainHash = c.webSearchChainHash()
	}
	return scope
}

func (c *ApprovalCoordinator) webSearchGrantHash(resource string) string {
	key := resource
	if c.webSearchChainHash != nil {
		key += "|" + c.webSearchChainHash()
	}
	return hashString(key)
}

func randomApprovalID() string {
	return fmt.Sprintf("apr-%d", time.Now().UnixNano())
}
