package agent

import (
	"bytes"
	"context"
	"encoding/json"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// acpApprovalBroker bridges synchronous Omniflow-ACP permission requests
// (session/request_permission over acp-stdio) to Sasmita's approval
// coordinator. It captures the run context at construction and passes that
// run context — never the transport's context.Background() — to Authorize, so
// cancelling a run unblocks the coordinator wait and the transport readLoop
// instead of deadlocking it.
type acpApprovalBroker struct {
	gate           ApprovalGate
	runCtx         context.Context
	runID          string
	checkpointID   string
	conversationID string
	mode           string
	projectID      string
	scopeRoots     []string
	allowedToolIDs []string
	enforceToolset bool
	// saveACP records the pending ACP approval in the separate ACP
	// checkpoint (#232); native checkpoint is not used for ACP pauses.
	saveACP func(context.Context, *domain.Approval) error
	emit    func(domain.AgentSignal)
}

var _ model.ApprovalBroker = (*acpApprovalBroker)(nil)

// normalizeACPArguments maps empty or nil agent arguments to "{}" before
// Authorize, so canResolve never fails with ErrApprovalStale on a missing echo.
func normalizeACPArguments(raw json.RawMessage) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || string(trimmed) == "null" {
		return json.RawMessage("{}")
	}
	return raw
}

// RequestApproval blocks on Sasmita's approval coordinator for one external
// tool call. Only an explicit allow proceeds, and only once: there is no
// always/grant verdict for ACP tools in v1. Cancellation (or any coordinator
// error) denies so the transport readLoop always settles.
func (b *acpApprovalBroker) RequestApproval(_ context.Context, req model.ToolApprovalRequest) model.ApprovalVerdict {
	args := normalizeACPArguments(req.Arguments)
	if b.gate == nil {
		return model.ApprovalDeny("acp approval is not configured")
	}
	verdict, err := b.gate.Authorize(b.runCtx, ApprovalRequest{
		RunID: b.runID, CheckpointID: b.checkpointID,
		ConversationID: b.conversationID, CallID: req.CallID, ToolID: req.ToolID,
		Mode: b.mode, ProjectID: b.projectID,
		Arguments: args, ScopeRoots: b.scopeRoots,
		Source: "acp", Egress: "local", PermissionProfile: "acp",
		Risk:           domain.ToolRisk("unknown"),
		AllowedToolIDs: b.allowedToolIDs, EnforceToolset: b.enforceToolset,
		ProviderSessionID: req.ProviderSessionID, AttemptID: req.AttemptID,
		OnPending: func(a *domain.Approval) error {
			if b.saveACP != nil {
				if err := b.saveACP(b.runCtx, a); err != nil {
					return err
				}
			}
			if b.emit != nil {
				emitCopy := *a
				b.emit(domain.AgentSignal{Kind: domain.AgentApprovalRequired, Approval: &emitCopy})
			}
			return nil
		},
	})
	if err != nil {
		if b.runCtx.Err() != nil {
			return model.ApprovalDeny("run was cancelled")
		}
		return model.ApprovalDeny(err.Error())
	}
	// The user answered a card. Announce the settled wait from the run itself,
	// sharing the emission with dispatchCalls.
	if verdict.ApprovalID != "" && b.emit != nil {
		b.emit(domain.AgentSignal{Kind: domain.AgentApprovalResolved})
	}
	if verdict.Denied || !verdict.Allowed {
		reason := verdict.Reason
		if reason == "" {
			reason = "tool was not approved"
		}
		return model.ApprovalDeny(reason)
	}
	return model.ApprovalAllowOnce()
}
