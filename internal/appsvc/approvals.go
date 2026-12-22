package appsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/runtime"
)

// approvalGateAdapter keeps the runtime's typed request out of the agent
// package: the agent knows only its own small port.
type approvalGateAdapter struct{ coordinator *runtime.ApprovalCoordinator }

func (a approvalGateAdapter) Authorize(ctx context.Context, req agent.ApprovalRequest) (agent.ApprovalResult, error) {
	result, err := a.coordinator.Authorize(ctx, runtime.ApprovalRequest{
		RunID: req.RunID, CheckpointID: req.CheckpointID, ConversationID: req.ConversationID,
		CallID: req.CallID, ToolID: req.ToolID, Mode: req.Mode, ProjectID: req.ProjectID,
		Arguments: req.Arguments, ScopeRoots: req.ScopeRoots,
		Source: req.Source, Egress: req.Egress,
		PermissionProfile: req.PermissionProfile, Risk: req.Risk,
		AllowedToolIDs: req.AllowedToolIDs, EnforceToolset: req.EnforceToolset,
		OnPending:         req.OnPending,
		ProviderSessionID: req.ProviderSessionID, AttemptID: req.AttemptID,
	})
	return agent.ApprovalResult{Allowed: result.Allowed, Denied: result.Denied, ApprovalID: result.ApprovalID, Reason: result.Reason}, err
}

// GetApproval returns the stored decision record, including its argument hash
// and policy snapshot. It is the typed read used after a restart.
func (s *Service) GetApproval(ctx context.Context, id string) (*domain.Approval, error) {
	return s.store.GetApproval(ctx, id)
}

// PendingApprovals lists approvals that still need an answer after a restart.
func (s *Service) PendingApprovals(ctx context.Context, conversationID string) ([]domain.Approval, error) {
	all, err := s.store.ListApprovals(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Approval, 0, len(all))
	for _, a := range all {
		if a.Status == domain.ApprovalPending {
			out = append(out, a)
		}
	}
	return out, nil
}

// ResolveApproval records allow once / always in this project / deny. If the
// arguments on the table differ from the bound hash, the decision is rejected
// and the run keeps waiting for a fresh approval (TAD §15.8).
//
// A live waiter is woken in place and keeps its stream (nil handle). When no
// waiter exists — the card was hydrated after a restart and its root run is
// interrupted — the decision auto-resumes the root run (#230): the returned
// handle is the new attempt's stream, which replaces the old one. The
// original run row stays interrupted; replay re-Authorizes the pending call
// against the recorded decision (#229), so Allow executes it and Deny feeds
// the denied result back to the model.
//
// Finding 5: there is no "Continue stays available" fallback. If the root
// run cannot be loaded or the auto-resume fails to start, ResolveApproval
// returns that error — the decision is already persisted (it is not rolled
// back), and the error says so, so the caller never mistakes a masked
// failure for a resumed run. The one deliberate no-resume case is the ACP
// gate below: without proven native continuation the decision stays bound
// to its exact session/call/policy, no Turn is replayed against a new
// agent, and the run stays interrupted (no Continue is offered either).
//
// Bug 7 (#275) adds one more deliberate no-resume case: if another attempt
// of the same origin is already active (e.g. a manual Continue won the
// race), the auto-resume's ErrActiveAttempt is swallowed — the decision
// stands, no second attempt starts, and the UI sees no error. A manual
// Continue in the same situation still surfaces ErrActiveAttempt (which
// wraps ErrIllegalTransition).
func (s *Service) ResolveApproval(ctx context.Context, approvalID, decision string, arguments json.RawMessage) (*RunHandle, error) {
	approval, err := s.store.GetApproval(ctx, approvalID)
	if err != nil {
		return nil, err
	}
	hadWaiter := s.approvals.HasWaiter(approvalID)
	if err := s.approvals.Resolve(ctx, approvalID, decision, arguments); err != nil {
		return nil, err
	}
	if hadWaiter {
		return nil, nil
	}
	run, err := s.store.GetRun(ctx, approval.RunID)
	if err != nil {
		return nil, fmt.Errorf("approval %s decision recorded; load its run to auto-resume: %w", approvalID, err)
	}
	rootID := approval.RunID
	if run.OriginalRunID != "" {
		rootID = run.OriginalRunID
	}
	root, err := s.store.GetRun(ctx, rootID)
	if err != nil {
		return nil, fmt.Errorf("approval %s decision recorded; load root run %s to auto-resume: %w", approvalID, rootID, err)
	}
	if root.Status != domain.RunInterrupted {
		// Already settled by another path (e.g. a concurrent resume):
		// nothing to start, and the recorded decision stands.
		return nil, nil
	}
	// ACP gate (#230/#232): a decision recorded after restart must never
	// auto-resume against a new agent without proven continuation. The
	// decision stays recorded (bound to its exact session/call/policy);
	// the run stays interrupted and no Turn is replayed.
	s.enrichRun(ctx, root)
	if domain.ProviderKind(root.ProviderKind).IsACP() && !root.Continuable {
		return nil, nil
	}
	handle, err := s.ResumeRun(ctx, rootID)
	if err != nil {
		if errors.Is(err, domain.ErrActiveAttempt) {
			// Another attempt of this origin is already active (#275):
			// the decision stands and the caller sees no error.
			return nil, nil
		}
		return nil, fmt.Errorf("approval %s decision recorded; auto-resume of run %s failed: %w", approvalID, rootID, err)
	}
	return handle, nil
}
