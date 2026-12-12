package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// ACP checkpointing (#232): a separate observation model under its own key.
// Native in-flight Turn statuses are never imposed on ACP runs, and ACP
// observations never become native tool calls or tool_results.

func (l *loopAgent) providerIsACP(provider model.ModelProvider) bool {
	if l.req.ProviderKind == model.ProviderACP {
		return true
	}
	if aware, ok := provider.(model.ProviderKindAware); ok {
		return aware.ProviderKind() == model.ProviderACP
	}
	return false
}

func (l *loopAgent) initACP(ctx context.Context, provider model.ModelProvider) error {
	if !l.providerIsACP(provider) {
		return nil
	}
	l.isACP = true
	// Load any prior ACP checkpoint for this root.
	if store := l.engine.cfg.States; store != nil && l.checkpointID() != "" {
		if raw, ok, err := store.Get(ctx, domain.ACPCheckpointKey(l.checkpointID())); err == nil && ok {
			var ck domain.ACPCheckpoint
			if json.Unmarshal(raw, &ck) == nil && ck.Version == domain.ACPCheckpointVersion {
				l.acp = &ck
			}
		}
	}
	if l.req.ACPContinuation != nil {
		cp, ok := provider.(model.ACPContinuationProvider)
		if !ok || !cp.ACPContinuationGuarantee().Valid() {
			return domain.ErrACPNotContinuable
		}
		if l.acp == nil || l.acp.ProviderSessionID != l.req.ACPContinuation.ProviderSessionID ||
			l.acp.ContinuationRef == "" || l.acp.ContinuationRef != l.req.ACPContinuation.ContinuationRef ||
			l.req.ACPContinuation.ContinuationRef == l.req.ACPContinuation.ProviderSessionID {
			return domain.ErrACPNotContinuable
		}
		l.acp.AttemptID = l.req.RunID
		if len(l.acp.Attempts) == 0 || l.acp.Attempts[len(l.acp.Attempts)-1] != l.req.RunID {
			l.acp.Attempts = append(l.acp.Attempts, l.req.RunID)
		}
		l.acp.StreamStatus = domain.ACPStreamRunning
		return l.saveACP(ctx)
	}
	if l.acp == nil {
		l.acp = &domain.ACPCheckpoint{
			Version: domain.ACPCheckpointVersion, RunID: l.checkpointID(),
			AttemptID: l.req.RunID, Attempts: []string{l.req.RunID},
			StreamStatus: domain.ACPStreamRunning,
		}
		return l.saveACP(ctx)
	}
	return nil
}

func (l *loopAgent) saveACP(ctx context.Context) error {
	store := l.engine.cfg.States
	if store == nil || l.acp == nil || l.checkpointID() == "" {
		return nil
	}
	l.acp.UpdatedAt = time.Now()
	raw, err := json.Marshal(l.acp)
	if err != nil {
		return fmt.Errorf("acp checkpoint marshal: %w", err)
	}
	if err := store.Set(ctx, domain.ACPCheckpointKey(l.checkpointID()), raw); err != nil {
		return fmt.Errorf("acp checkpoint save: %w", err)
	}
	return nil
}

func (l *loopAgent) recordACPPendingApproval(ctx context.Context, a *domain.Approval) error {
	if l.acp == nil {
		l.acp = &domain.ACPCheckpoint{
			Version: domain.ACPCheckpointVersion, RunID: l.checkpointID(),
			AttemptID: l.req.RunID, Attempts: []string{l.req.RunID},
		}
	}
	if a.ProviderSessionID != "" {
		l.acp.ProviderSessionID = a.ProviderSessionID
	}
	l.acp.PendingApprovalID = a.ID
	l.acp.StreamStatus = "awaiting_approval"
	return l.saveACP(ctx)
}

func (l *loopAgent) finishACP(ctx context.Context, status string) error {
	if l.acp == nil {
		return nil
	}
	l.acp.StreamStatus = status
	if status == domain.ACPStreamCompleted {
		l.acp.PendingApprovalID = ""
	}
	return l.saveACP(ctx)
}

// acpObservationFor turns one streamed ToolObserved event into an auditable
// ToolActivity. Stale/duplicate events (session/attempt mismatch, or a
// provider-guaranteed seq at/below the last applied seq) are recorded with
// Stale=true and never mutate active checkpoint state.
func (l *loopAgent) acpObservationFor(ctx context.Context, ev model.StreamEvent, tc *model.ToolCall) (domain.ToolActivity, error) {
	sess := tc.ProviderSessionID
	if sess == "" {
		sess = ev.ProviderSessionID
	}
	attempt := tc.AttemptID
	if attempt == "" {
		attempt = ev.AttemptID
	}
	if attempt == "" {
		attempt = l.req.RunID
	}
	outcome := tc.Outcome
	if outcome == "" {
		outcome = domain.ACPOutcomeUnknown
	}
	observedAt := tc.ObservedAt
	if observedAt.IsZero() {
		observedAt = time.Now()
	}
	var seqPtr *int64
	if tc.HasSeq {
		v := tc.Seq
		seqPtr = &v
	}
	stale := false
	if l.acp != nil {
		if sess != "" && l.acp.ProviderSessionID != "" && sess != l.acp.ProviderSessionID {
			stale = true
		}
		if attempt != "" && l.acp.AttemptID != "" && attempt != l.acp.AttemptID {
			stale = true
		}
		if tc.SeqGuaranteed && tc.HasSeq && l.acp.LastSeq != nil && tc.Seq <= *l.acp.LastSeq {
			stale = true
		}
	}
	obs := domain.ACPObservation{
		ProviderSessionID: sess, AttemptID: attempt, ExternalCallID: tc.ID,
		ToolID: tc.Name, Arguments: append(json.RawMessage(nil), tc.Input...),
		ObservedAt: observedAt, Outcome: outcome, Seq: seqPtr, Cursor: tc.Cursor,
		SeqGuaranteed: tc.SeqGuaranteed, Stale: stale,
	}
	if l.acp != nil {
		l.acp.Observations = append(l.acp.Observations, obs)
		if !stale {
			if sess != "" {
				l.acp.ProviderSessionID = sess
			}
			if attempt != "" {
				l.acp.AttemptID = attempt
			}
			// A continuation ref equal to the session ID is the session ID
			// conflated (finding 3): only a distinct opaque ref counts.
			if tc.ContinuationRef != "" && tc.ContinuationRef != sess {
				l.acp.ContinuationRef = tc.ContinuationRef
			} else if ev.ContinuationRef != "" && ev.ContinuationRef != sess {
				l.acp.ContinuationRef = ev.ContinuationRef
			}
			if tc.SeqGuaranteed && tc.HasSeq {
				v := tc.Seq
				l.acp.LastSeq = &v
				l.acp.LastCursor = tc.Cursor
			}
			l.acp.StreamStatus = domain.ACPStreamRunning
		}
		if err := l.saveACP(ctx); err != nil {
			return domain.ToolActivity{}, err
		}
	}
	return domain.ToolActivity{
		CallID: tc.ID, Name: tc.Name, Input: tc.Input, Egress: "local", Executed: !stale,
		ProviderSessionID: sess, AttemptID: attempt, Outcome: outcome,
		ObservedAt: observedAt, Seq: seqPtr, Stale: stale,
	}, nil
}
