package appsvc

import (
	"context"
	"encoding/json"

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
		OnPending: req.OnPending,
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
// and the run keeps waiting for a fresh approval (TAD §15.8). The run state is
// not touched here: the resumed run owns the waiting -> running transition.
func (s *Service) ResolveApproval(ctx context.Context, approvalID, decision string, arguments json.RawMessage) error {
	return s.approvals.Resolve(ctx, approvalID, decision, arguments)
}
