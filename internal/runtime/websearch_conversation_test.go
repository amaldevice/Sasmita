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

type noFindStore struct{ approvalStoreFake }

func (f *noFindStore) FindApproval(_ context.Context, _, _, _, _ string) (*domain.Approval, error) {
	return nil, domain.ErrApprovalNotFound
}

type resumeConversationStore struct {
	approvalStoreFake
	resolved *domain.Approval
	created  []*domain.Approval
}

func (f *resumeConversationStore) FindApproval(_ context.Context, _, callID, _, _ string) (*domain.Approval, error) {
	if callID == "call-resume" && f.resolved != nil {
		copy := *f.resolved
		return &copy, nil
	}
	return nil, domain.ErrApprovalNotFound
}

func (f *resumeConversationStore) CreateApproval(_ context.Context, a *domain.Approval) error {
	copy := *a
	f.created = append(f.created, &copy)
	f.approval = &copy
	return nil
}

func (f *resumeConversationStore) SupersedeApproval(_ context.Context, id string) error {
	if f.resolved != nil && f.resolved.ID == id {
		f.resolved.Status = domain.ApprovalSuperseded
	}
	return nil
}

// A persisted allow_conversation decision must not deny a resumed call; it is
// superseded and a fresh card is opened because the allowance was in-memory.
func TestWebSearchConversationApprovalResumesWithFreshCard(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	args := json.RawMessage(`{"query":"x"}`)
	store := &resumeConversationStore{resolved: &domain.Approval{
		ID: "apr-old", RunID: "run", ConversationID: "conv", CallID: "call-resume",
		ToolID: "websearch", Status: domain.ApprovalResolved, Decision: domain.ApprovalAllowConversation,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
	}}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	result, _ := coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run", ConversationID: "conv", CallID: "call-resume", ToolID: "websearch", Arguments: args,
	})
	if result.Allowed || result.Denied {
		t.Fatalf("resumed call should wait on a fresh card: %+v", result)
	}
	if store.resolved.Status != domain.ApprovalSuperseded {
		t.Fatalf("old decision status = %q", store.resolved.Status)
	}
	if len(store.created) != 1 || store.created[0].ID == "apr-old" {
		t.Fatalf("fresh cards = %+v", store.created)
	}
}

// A conversation allowance is invalidated by a policy redeploy or a provider
// chain change, because it is scoped to the snapshot that created it.
func TestWebSearchConversationAllowanceScopedToSnapshot(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	args := json.RawMessage(`{"query":"x"}`)
	store := &noFindStore{}
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-conv", RunID: "run", ConversationID: "conv", ToolID: "websearch",
		Status: domain.ApprovalPending, Arguments: args,
		ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
	}); err != nil {
		t.Fatal(err)
	}
	chainHash := "h1"
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	coordinator.SetWebSearchChainHash(func() string { return chainHash })
	if err := coordinator.Resolve(ctx, "apr-conv", domain.ApprovalAllowConversation, args); err != nil {
		t.Fatal(err)
	}
	req := func(callID string) runtime.ApprovalRequest {
		return runtime.ApprovalRequest{
			RunID: "run-2", ConversationID: "conv", CallID: callID, ToolID: "websearch", Arguments: args,
		}
	}
	if result, err := coordinator.Authorize(ctx, req("call-1")); err != nil || !result.Allowed {
		t.Fatalf("allowance did not apply: %+v err %v", result, err)
	}

	chainHash = "h2"
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	result, err := coordinator.Authorize(waitCtx, req("call-2"))
	if err == nil || result.Allowed {
		t.Fatalf("allowance survived chain change: %+v err %v", result, err)
	}
}
