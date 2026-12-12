package runtime_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
)

// policyChangeStore229 is a faithful in-memory ApprovalStore: exact-binding
// lookup, pending-by-call lookup, and supersession transitions.
type policyChangeStore229 struct {
	byID       map[string]*domain.Approval
	superseded []string
	created    []*domain.Approval
}

func newPolicyChangeStore229() *policyChangeStore229 {
	return &policyChangeStore229{byID: map[string]*domain.Approval{}}
}
func (s *policyChangeStore229) CreateApproval(_ context.Context, a *domain.Approval) error {
	c := *a
	s.byID[a.ID] = &c
	s.created = append(s.created, &c)
	return nil
}
func (s *policyChangeStore229) GetApproval(_ context.Context, id string) (*domain.Approval, error) {
	a, ok := s.byID[id]
	if !ok {
		return nil, domain.ErrApprovalNotFound
	}
	c := *a
	return &c, nil
}
func (s *policyChangeStore229) FindApproval(_ context.Context, runID, callID, argsHash, policyHash string) (*domain.Approval, error) {
	for _, a := range s.byID {
		if a.RunID == runID && a.CallID == callID && a.ArgsHash == argsHash && a.PolicyHash == policyHash {
			c := *a
			return &c, nil
		}
	}
	return nil, domain.ErrApprovalNotFound
}
func (s *policyChangeStore229) FindPendingApprovalByCall(_ context.Context, runID, callID string) (*domain.Approval, error) {
	for _, a := range s.byID {
		if a.RunID == runID && a.CallID == callID && a.Status == domain.ApprovalPending {
			c := *a
			return &c, nil
		}
	}
	return nil, domain.ErrApprovalNotFound
}
func (s *policyChangeStore229) ResolveApproval(_ context.Context, id, status, decision string, at time.Time) error {
	a, ok := s.byID[id]
	if !ok {
		return domain.ErrApprovalNotFound
	}
	a.Status, a.Decision, a.ResolvedAt = status, decision, &at
	return nil
}
func (s *policyChangeStore229) SupersedeApproval(_ context.Context, id string) error {
	a, ok := s.byID[id]
	if !ok {
		return domain.ErrApprovalNotFound
	}
	a.Status = domain.ApprovalSuperseded
	s.superseded = append(s.superseded, id)
	return nil
}
func (s *policyChangeStore229) AddGrant(_ context.Context, _ *domain.PolicyGrant) error { return nil }
func (s *policyChangeStore229) HasGrant(_ context.Context, _, _, _, _ string) (bool, error) {
	return false, nil
}

// A policy redeploy while a card is pending on an interrupted run must retire
// the old card and open a new one bound to the current snapshot (#229).
func TestAuthorizeSupersedesStalePendingCardOnPolicyChange(t *testing.T) {
	ctx := context.Background()
	args := json.RawMessage(`{"name":"chart","content":"x","overwrite":true}`)
	engine := policy.New()
	store := newPolicyChangeStore229()
	oldHash := engine.Snapshot().Hash
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-old", RunID: "run-1", ConversationID: "conv-1", CallID: "write-1",
		ToolID: "write_artifact", Status: domain.ApprovalPending,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: oldHash,
	}); err != nil {
		t.Fatal(err)
	}
	engine.Version = "v2"
	newHash := engine.Snapshot().Hash
	if newHash == oldHash {
		t.Fatal("policy snapshot hash did not change with Version bump")
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	var shown *domain.Approval
	waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_, err := coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run-1", CheckpointID: "run-1", ConversationID: "conv-1", CallID: "write-1",
		ToolID: "write_artifact", Arguments: args,
		OnPending: func(a *domain.Approval) error { shown = a; return nil },
	})
	if err == nil {
		t.Fatal("Authorize returned without waiting on the new card")
	}
	if len(store.superseded) != 1 || store.superseded[0] != "apr-old" {
		t.Fatalf("superseded = %v, want exactly the stale apr-old card", store.superseded)
	}
	if shown == nil || shown.ID == "apr-old" || shown.PolicyHash != newHash {
		t.Fatalf("new card = %+v, want a fresh card bound to the current policy hash %s", shown, newHash)
	}
	if old, _ := store.GetApproval(ctx, "apr-old"); old.Status != domain.ApprovalSuperseded {
		t.Fatalf("old card status = %s, want superseded", old.Status)
	}
}
