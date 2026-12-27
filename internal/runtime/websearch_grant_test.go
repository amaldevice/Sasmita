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

type webSearchGrantStore struct {
	approvalStoreFake
	grantHash string
}

func (f *webSearchGrantStore) ResolveApprovalWithGrant(ctx context.Context, id, decision string, at time.Time, g *domain.PolicyGrant) error {
	if err := f.approvalStoreFake.ResolveApprovalWithGrant(ctx, id, decision, at, g); err != nil {
		return err
	}
	if g != nil {
		f.grantHash = g.ResourceHash
	}
	return nil
}

func (f *webSearchGrantStore) HasGrant(_ context.Context, _, _, resourceHash, _ string) (bool, error) {
	return resourceHash == f.grantHash && f.grantHash != "", nil
}

func (f *webSearchGrantStore) FindApproval(_ context.Context, _, callID, _, _ string) (*domain.Approval, error) {
	if callID != "call-grant" {
		return nil, domain.ErrApprovalNotFound
	}
	return f.approvalStoreFake.GetApproval(context.Background(), "")
}

// A project grant must be created and looked up with the same chain-bound
// resource hash; changing the chain invalidates it.
func TestWebSearchGrantFollowsChainHash(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	store := &webSearchGrantStore{}
	args := json.RawMessage(`{"query":"x"}`)
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-grant", RunID: "run", ConversationID: "conv", CallID: "call-grant", ToolID: "websearch",
		Status: domain.ApprovalPending, Arguments: args,
		ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
		Action: "Mencari web", Resource: "x",
	}); err != nil {
		t.Fatal(err)
	}
	chainHash := "chain-a"
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	coordinator.SetWebSearchChainHash(func() string { return chainHash })
	if err := coordinator.Resolve(ctx, "apr-grant", domain.ApprovalAlways, args); err != nil {
		t.Fatal(err)
	}
	result, err := coordinator.Authorize(ctx, runtime.ApprovalRequest{
		RunID: "run-2", ConversationID: "conv", CallID: "call-2", ToolID: "websearch", Arguments: args,
	})
	if err != nil || !result.Allowed {
		t.Fatalf("grant did not match authorize lookup: %+v err %v", result, err)
	}
	chainHash = "chain-b"
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	result, err = coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run-3", ConversationID: "conv", CallID: "call-3", ToolID: "websearch", Arguments: args,
	})
	if err == nil || result.Allowed {
		t.Fatalf("grant survived chain change: %+v err %v", result, err)
	}
}
