package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
)

// guardStore enforces the same transition table as the SQLite repository, so
// the properties below exercise the coordinator against a store that cannot be
// talked into overwriting a decision.
type guardStore struct {
	mu        sync.Mutex
	order     map[string]int
	approvals map[string]*domain.Approval
	grants    []*domain.PolicyGrant
}

func newGuardStore() *guardStore {
	return &guardStore{order: map[string]int{}, approvals: map[string]*domain.Approval{}}
}

func (s *guardStore) CreateApproval(_ context.Context, a *domain.Approval) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !domain.ValidApprovalStatus(a.Status) {
		return domain.ErrIllegalApprovalTransition
	}
	copy := *a
	s.order[a.ID] = len(s.order) + 1
	s.approvals[a.ID] = &copy
	return nil
}

func (s *guardStore) GetApproval(_ context.Context, id string) (*domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.approvals[id]
	if a == nil {
		return nil, domain.ErrApprovalNotFound
	}
	copy := *a
	return &copy, nil
}

func (s *guardStore) FindApproval(_ context.Context, runID, callID, argsHash, policyHash string) (*domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var best *domain.Approval
	for _, a := range s.approvals {
		if a.RunID != runID || a.CallID != callID || a.ArgsHash != argsHash || a.PolicyHash != policyHash {
			continue
		}
		if best == nil || s.order[a.ID] > s.order[best.ID] {
			best = a
		}
	}
	if best == nil {
		return nil, domain.ErrApprovalNotFound
	}
	copy := *best
	return &copy, nil
}

func (s *guardStore) ResolveApproval(_ context.Context, id, status, decision string, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.approvals[id]
	if a == nil {
		return domain.ErrApprovalNotFound
	}
	if !domain.ApprovalStatus(a.Status).CanTransitionTo(domain.ApprovalStatus(status)) {
		return domain.ErrIllegalApprovalTransition
	}
	if !domain.ValidDecision(decision) {
		return domain.ErrInvalidDecision
	}
	a.Status, a.Decision, a.ResolvedAt = status, decision, &at
	return nil
}

func (s *guardStore) SupersedeApproval(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.approvals[id]
	if a == nil {
		return domain.ErrApprovalNotFound
	}
	if !domain.ApprovalStatus(a.Status).CanTransitionTo(domain.ApprovalStatusSuperseded) {
		return domain.ErrIllegalApprovalTransition
	}
	a.Status = domain.ApprovalSuperseded
	return nil
}

func (s *guardStore) AddGrant(_ context.Context, g *domain.PolicyGrant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.grants = append(s.grants, g)
	return nil
}

func (s *guardStore) HasGrant(_ context.Context, _, _, _, _ string) (bool, error) {
	return false, nil
}

// A long random sequence of resolves, stale echoes and supersedes must never
// change a first decision or resurrect a superseded card.
func TestApprovalTransitionPropertyNoIllegalOverwrite(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	store := newGuardStore()
	bound := &domain.Approval{
		ID: "apr-guard", RunID: "run-1", CallID: "call-1", ToolID: "write_artifact",
		Mode: "chat", Status: domain.ApprovalPending, Arguments: args,
		ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
		CreatedAt: time.Now(),
	}
	if err := store.CreateApproval(ctx, bound); err != nil {
		t.Fatal(err)
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	rng := rand.New(rand.NewSource(126))
	decisions := []string{domain.ApprovalAllowOnce, domain.ApprovalDeny}
	changed := json.RawMessage(`{"name":"other","overwrite":true}`)

	for i := 0; i < 120; i++ {
		echo := args
		if rng.Intn(3) == 0 {
			echo = changed
		}
		decision := decisions[rng.Intn(len(decisions))]
		err := coordinator.Resolve(ctx, bound.ID, decision, echo)

		stored, getErr := store.GetApproval(ctx, bound.ID)
		if getErr != nil {
			t.Fatal(getErr)
		}
		if !domain.ValidApprovalStatus(stored.Status) {
			t.Fatalf("iteration %d: impossible status %q", i, stored.Status)
		}
		switch stored.Status {
		case domain.ApprovalResolved:
			if err == nil && stored.Decision != decision {
				t.Fatalf("iteration %d: persisted %q, decided %q", i, stored.Decision, decision)
			}
			if err != nil && !errors.Is(err, domain.ErrApprovalResolved) && !errors.Is(err, domain.ErrApprovalStale) {
				t.Fatalf("iteration %d: resolve after decision = %v", i, err)
			}
		case domain.ApprovalPending:
			if err != nil && !errors.Is(err, domain.ErrApprovalStale) {
				t.Fatalf("iteration %d: resolve error = %v", i, err)
			}
			if stored.Decision != "" || stored.ResolvedAt != nil {
				t.Fatalf("iteration %d: pending card carries a decision: %+v", i, stored)
			}
		case domain.ApprovalSuperseded:
			if err == nil {
				t.Fatalf("iteration %d: superseded card was resolved", i)
			}
		}

		if rng.Intn(5) == 0 {
			before := stored.Status
			err := store.SupersedeApproval(ctx, bound.ID)
			after, _ := store.GetApproval(ctx, bound.ID)
			if before == domain.ApprovalPending && (err != nil || after.Status != domain.ApprovalSuperseded) {
				t.Fatalf("iteration %d: pending supersede = %v, status %q", i, err, after.Status)
			}
			if before != domain.ApprovalPending && !errors.Is(err, domain.ErrIllegalTransition) {
				t.Fatalf("iteration %d: supersede of %q = %v", i, before, err)
			}
		}
	}
}

// The process-local allowance is keyed by conversation and bound to the policy
// snapshot and provider chain that created it. Every invalidation path must
// remove the bypass; clearing by conversation is explicit and immediate.
func TestConversationAllowanceScopeAndExplicitClear(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	args := json.RawMessage(`{"query":"x"}`)
	changed := json.RawMessage(`{"query":"y"}`)
	store := newGuardStore()
	bound := &domain.Approval{
		ID: "apr-conv-guard", RunID: "run-1", ConversationID: "conv-1", CallID: "call-1",
		ToolID: "websearch", Mode: "chat", Status: domain.ApprovalPending,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
		CreatedAt: time.Now(),
	}
	if err := store.CreateApproval(ctx, bound); err != nil {
		t.Fatal(err)
	}
	chain := "h1"
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	coordinator.SetWebSearchChainHash(func() string { return chain })
	if err := coordinator.Resolve(ctx, bound.ID, domain.ApprovalAllowConversation, args); err != nil {
		t.Fatal(err)
	}

	allowed := func(conversationID, callID string, request json.RawMessage) bool {
		t.Helper()
		waitCtx, cancel := context.WithTimeout(ctx, 5*time.Millisecond)
		defer cancel()
		result, _ := coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
			RunID: "run-2", ConversationID: conversationID, CallID: callID,
			ToolID: "websearch", Arguments: request,
		})
		return result.Allowed
	}
	if !allowed("conv-1", "call-2", args) {
		t.Fatal("conversation allowance did not apply")
	}
	// A changed argument stays inside the same conversation allowance by design
	// (SKILL.md: the allowance is not a pair-bound decision).
	if !allowed("conv-1", "call-3", changed) {
		t.Fatal("same-conversation call was not covered by the allowance")
	}
	if allowed("conv-2", "call-4", args) {
		t.Fatal("allowance crossed to another conversation")
	}

	chain = "h2"
	if allowed("conv-1", "call-5", args) {
		t.Fatal("allowance survived a provider chain change")
	}
	chain = "h1"
	if !allowed("conv-1", "call-6", args) {
		t.Fatal("allowance did not return with its chain")
	}

	engine.Version = "v2"
	if allowed("conv-1", "call-7", args) {
		t.Fatal("allowance survived a policy redeploy")
	}
	engine.Version = "v1"
	if !allowed("conv-1", "call-8", args) {
		t.Fatal("allowance did not return with its policy snapshot")
	}

	coordinator.ClearConversationAllowance("conv-1")
	if allowed("conv-1", "call-9", args) {
		t.Fatal("cleared allowance still authorized a call")
	}
}
