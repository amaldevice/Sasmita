package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
)

type propertyApprovalStore struct {
	approvals map[string]*domain.Approval
	grants    []domain.PolicyGrant
}

func newPropertyApprovalStore() *propertyApprovalStore {
	return &propertyApprovalStore{approvals: make(map[string]*domain.Approval)}
}

func (s *propertyApprovalStore) CreateApproval(_ context.Context, a *domain.Approval) error {
	cp := *a
	s.approvals[a.ID] = &cp
	return nil
}

func (s *propertyApprovalStore) GetApproval(_ context.Context, id string) (*domain.Approval, error) {
	a, ok := s.approvals[id]
	if !ok {
		return nil, domain.ErrApprovalNotFound
	}
	cp := *a
	return &cp, nil
}

func (s *propertyApprovalStore) FindApproval(_ context.Context, runID, callID, argsHash, policyHash string) (*domain.Approval, error) {
	var best *domain.Approval
	for _, a := range s.approvals {
		if a.RunID == runID && a.CallID == callID && a.ArgsHash == argsHash && a.PolicyHash == policyHash {
			cp := *a
			best = &cp
		}
	}
	if best == nil {
		return nil, domain.ErrApprovalNotFound
	}
	return best, nil
}

func (s *propertyApprovalStore) ResolveApproval(_ context.Context, id, status, decision string, at time.Time) error {
	a, ok := s.approvals[id]
	if !ok || a.Status != domain.ApprovalPending {
		return domain.ErrNotFound
	}
	a.Status = status
	a.Decision = decision
	a.ResolvedAt = &at
	return nil
}

func (s *propertyApprovalStore) SupersedeApproval(_ context.Context, id string) error {
	a, ok := s.approvals[id]
	if !ok {
		return domain.ErrNotFound
	}
	a.Status = domain.ApprovalSuperseded
	return nil
}

func (s *propertyApprovalStore) AddGrant(_ context.Context, g *domain.PolicyGrant) error {
	s.grants = append(s.grants, *g)
	return nil
}

func (s *propertyApprovalStore) HasGrant(_ context.Context, projectID, toolID, resourceHash, policyHash string) (bool, error) {
	for _, g := range s.grants {
		if g.ProjectID == projectID && g.ToolID == toolID && g.ResourceHash == resourceHash && g.PolicyHash == policyHash {
			return true, nil
		}
	}
	return false, nil
}

// Property for commit 8b80b0a: Resolve must fail closed unless echoed
// arguments hash identically to the bound approval and policy snapshot matches.
func TestPropertyApprovalResolveRequiresExactBoundArgsAndPolicy(t *testing.T) {
	decisions := []string{
		domain.ApprovalAllowOnce,
		domain.ApprovalAllowConversation,
		domain.ApprovalAlways,
		domain.ApprovalDeny,
	}
	prop := func(boundCmd, echoedCmd string, decisionIdx uint8, bumpPolicy, emptyEcho bool) bool {
		ctx := context.Background()
		engine := policy.New()
		store := newPropertyApprovalStore()
		boundArgs, _ := json.Marshal(map[string]string{"command": boundCmd})
		if err := store.CreateApproval(ctx, &domain.Approval{
			ID: "apr-prop", RunID: "run-1", ConversationID: "conv-1", CallID: "call-1",
			ToolID: "websearch", ProjectID: "p1", Status: domain.ApprovalPending,
			Arguments: boundArgs, ArgsHash: policy.HashArguments(boundArgs),
			PolicyHash: engine.Snapshot().Hash, Resource: "websearch",
		}); err != nil {
			return false
		}
		coord := runtime.NewApprovalCoordinator(store, engine)
		if bumpPolicy {
			engine.Version = "v2"
		}
		var echo json.RawMessage
		if !emptyEcho {
			echo, _ = json.Marshal(map[string]string{"command": echoedCmd})
		}
		dec := decisions[int(decisionIdx)%len(decisions)]
		err := coord.Resolve(ctx, "apr-prop", dec, echo)

		exactMatch := !emptyEcho && policy.HashArguments(echo) == policy.HashArguments(boundArgs) && !bumpPolicy
		if exactMatch {
			if err != nil {
				return false
			}
			got, _ := store.GetApproval(ctx, "apr-prop")
			return got.Status == domain.ApprovalResolved && got.Decision == dec
		}
		if !errors.Is(err, domain.ErrApprovalStale) {
			return false
		}
		got, _ := store.GetApproval(ctx, "apr-prop")
		return got.Status == domain.ApprovalPending && len(store.grants) == 0
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 150}); err != nil {
		t.Fatal(err)
	}
}

type scopeScenario struct {
	ConvA       string
	ConvB       string
	QueryA      string
	QueryB      string
	Chain1      string
	Chain2      string
	Policy2     string
	Restart     bool
	ChangeChain bool
	ChangePol   bool
}

func (scopeScenario) Generate(r *rand.Rand, _ int) reflect.Value {
	pick := func(prefix string) string { return fmt.Sprintf("%s-%d", prefix, r.Intn(50)) }
	return reflect.ValueOf(scopeScenario{
		ConvA:       pick("conv"),
		ConvB:       pick("conv") + "-other",
		QueryA:      pick("q"),
		QueryB:      pick("q") + "-next",
		Chain1:      pick("chain-a"),
		Chain2:      pick("chain-b") + "-diff",
		Policy2:     fmt.Sprintf("v%d", 2+r.Intn(20)),
		Restart:     r.Intn(2) == 1,
		ChangeChain: r.Intn(2) == 1,
		ChangePol:   r.Intn(2) == 1,
	})
}

// Property for commits 030c49f, c901d87, 39857a4:
//  1. allow_conversation never creates a PolicyGrant.
//  2. allow_conversation applies in-process only for the matching conversation,
//     policy snapshot, and web search chain hash.
//  3. After a restart, persisted allow_conversation is superseded and opens a fresh card.
func TestPropertyWebSearchConversationAllowanceScopingAndRestart(t *testing.T) {
	prop := func(sc scopeScenario) bool {
		ctx := context.Background()
		engine := policy.New()
		store := newPropertyApprovalStore()
		argsA, _ := json.Marshal(map[string]string{"query": sc.QueryA})
		argsB, _ := json.Marshal(map[string]string{"query": sc.QueryB})

		if err := store.CreateApproval(ctx, &domain.Approval{
			ID: "apr-1", RunID: "run-1", ConversationID: sc.ConvA, CallID: "call-1",
			ToolID: "websearch", ProjectID: "p1", Status: domain.ApprovalPending,
			Arguments: argsA, ArgsHash: policy.HashArguments(argsA),
			PolicyHash: engine.Snapshot().Hash, Resource: "websearch",
		}); err != nil {
			return false
		}

		chainHash := sc.Chain1
		coord := runtime.NewApprovalCoordinator(store, engine)
		coord.SetWebSearchChainHash(func() string { return chainHash })
		if err := coord.Resolve(ctx, "apr-1", domain.ApprovalAllowConversation, argsA); err != nil {
			return false
		}
		if len(store.grants) != 0 {
			return false
		}

		// Same conversation, policy, and chain: different query is allowed in-process.
		res, err := coord.Authorize(ctx, runtime.ApprovalRequest{
			RunID: "run-2", ConversationID: sc.ConvA, CallID: "call-2",
			ToolID: "websearch", ProjectID: "p1", Arguments: argsB,
		})
		if err != nil || !res.Allowed {
			return false
		}

		// Different conversation must wait on a card, not inherit allowance.
		waitCtx, cancel := context.WithTimeout(ctx, 10*time.Millisecond)
		resOther, errOther := coord.Authorize(waitCtx, runtime.ApprovalRequest{
			RunID: "run-3", ConversationID: sc.ConvB, CallID: "call-3",
			ToolID: "websearch", ProjectID: "p1", Arguments: argsA,
		})
		cancel()
		if errOther == nil || resOther.Allowed {
			return false
		}

		// Mutating chain, policy, or restarting invalidates the in-memory allowance.
		if sc.ChangeChain {
			chainHash = sc.Chain2
		}
		if sc.ChangePol {
			engine.Version = sc.Policy2
		}
		if sc.Restart {
			coord = runtime.NewApprovalCoordinator(store, engine)
			coord.SetWebSearchChainHash(func() string { return chainHash })
		}
		if sc.ChangeChain || sc.ChangePol || sc.Restart {
			w2, c2 := context.WithTimeout(ctx, 10*time.Millisecond)
			resAfter, errAfter := coord.Authorize(w2, runtime.ApprovalRequest{
				RunID: "run-1", ConversationID: sc.ConvA, CallID: "call-1",
				ToolID: "websearch", ProjectID: "p1", Arguments: argsA,
			})
			c2()
			if errAfter == nil || resAfter.Allowed || resAfter.Denied {
				return false
			}
			// If policy and chain didn't change, the old card must have been superseded on restart.
			if sc.Restart && !sc.ChangeChain && !sc.ChangePol {
				old, _ := store.GetApproval(ctx, "apr-1")
				if old.Status != domain.ApprovalSuperseded {
					return false
				}
			}
		}
		return true
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 40}); err != nil {
		t.Fatal(err)
	}
}
