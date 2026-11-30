package runtime_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
)

type webSearchApprovalStore struct{ approvalStoreFake }

func (f *webSearchApprovalStore) FindApproval(_ context.Context, _, callID, _, _ string) (*domain.Approval, error) {
	if callID != "call-web" {
		return nil, domain.ErrApprovalNotFound
	}
	return f.approvalStoreFake.GetApproval(context.Background(), "")
}

func TestWebSearchConversationAllowance(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	store := &webSearchApprovalStore{}
	args := json.RawMessage(`{"query":"current rules"}`)
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-web", RunID: "run-1", ConversationID: "conv-1", ToolID: "websearch",
		Status: domain.ApprovalPending, Arguments: args,
		ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
	}); err != nil {
		t.Fatal(err)
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	if err := coordinator.Resolve(ctx, "apr-web", domain.ApprovalAllowConversation, args); err != nil {
		t.Fatal(err)
	}
	result, err := coordinator.Authorize(ctx, runtime.ApprovalRequest{
		RunID: "run-2", ConversationID: "conv-1", CallID: "call-2", ToolID: "websearch",
		Arguments: args,
	})
	if err != nil || !result.Allowed {
		t.Fatalf("second search = %+v, err %v; want conversation allowance", result, err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	result, err = coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run-3", ConversationID: "conv-2", CallID: "call-3", ToolID: "websearch",
		Arguments: args,
	})
	if err == nil || result.Allowed {
		t.Fatalf("different conversation should not inherit allowance: %+v err %v", result, err)
	}
}

// Provider content cannot widen an approval: changing the bound query must
// fail closed even for a web search decision.
func TestWebSearchApprovalBindsExactQuery(t *testing.T) {
	ctx := context.Background()
	engine := policy.New()
	store := &webSearchApprovalStore{}
	bound := json.RawMessage(`{"query":"original"}`)
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-bound", RunID: "run", ConversationID: "conv", ToolID: "websearch",
		Status: domain.ApprovalPending, Arguments: bound,
		ArgsHash: policy.HashArguments(bound), PolicyHash: engine.Snapshot().Hash,
	}); err != nil {
		t.Fatal(err)
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	changed := json.RawMessage(`{"query":"injected by a page"}`)
	if err := coordinator.Resolve(ctx, "apr-bound", domain.ApprovalAllowConversation, changed); !errors.Is(err, domain.ErrApprovalStale) {
		t.Fatalf("resolve with changed query = %v, want ErrApprovalStale", err)
	}
}
