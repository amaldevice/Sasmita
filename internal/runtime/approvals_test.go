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

type approvalStoreFake struct {
	approval *domain.Approval
	grants   []*domain.PolicyGrant
}

func (f *approvalStoreFake) CreateApproval(_ context.Context, a *domain.Approval) error {
	copy := *a
	f.approval = &copy
	return nil
}
func (f *approvalStoreFake) GetApproval(_ context.Context, _ string) (*domain.Approval, error) {
	if f.approval == nil {
		return nil, domain.ErrApprovalNotFound
	}
	copy := *f.approval
	return &copy, nil
}
func (f *approvalStoreFake) FindApproval(_ context.Context, _, _, _, _ string) (*domain.Approval, error) {
	return f.GetApproval(context.Background(), "")
}
func (f *approvalStoreFake) ResolveApprovalWithGrant(_ context.Context, _, decision string, at time.Time, g *domain.PolicyGrant) error {
	f.approval.Status = domain.ApprovalResolved
	f.approval.Decision = decision
	f.approval.ResolvedAt = &at
	if g != nil {
		f.grants = append(f.grants, g)
	}
	return nil
}
func (f *approvalStoreFake) SupersedeApproval(_ context.Context, _ string) error {
	f.approval.Status = domain.ApprovalSuperseded
	return nil
}
func (f *approvalStoreFake) HasGrant(_ context.Context, _, _, _, _ string) (bool, error) {
	return false, nil
}

// grantMatchingStore remembers the exact resource hash written by an "always"
// decision and reports a hit only for a lookup with the same hash, mirroring
// the unique (project, tool, resource, policy) index in SQLite.
type grantMatchingStore struct {
	approvalStoreFake
	granted string
}

func (f *grantMatchingStore) ResolveApprovalWithGrant(ctx context.Context, id, decision string, at time.Time, g *domain.PolicyGrant) error {
	if err := f.approvalStoreFake.ResolveApprovalWithGrant(ctx, id, decision, at, g); err != nil {
		return err
	}
	if g != nil {
		f.granted = g.ResourceHash
	}
	return nil
}

func (f *grantMatchingStore) HasGrant(_ context.Context, _, _, resourceHash, _ string) (bool, error) {
	return resourceHash != "" && resourceHash == f.granted, nil
}

func (f *grantMatchingStore) FindApproval(_ context.Context, _, _, _, _ string) (*domain.Approval, error) {
	return nil, domain.ErrApprovalNotFound
}

// A write_artifact call without a name shows "artifact baru" on the card but has
// no concrete path to key a grant by. The "always" decision and the next
// HasGrant lookup must hash the same resource identifier, or the grant silently
// never matches and the user is asked again.
func TestAlwaysGrantMatchesWriteArtifactWithoutName(t *testing.T) {
	ctx := context.Background()
	args := json.RawMessage(`{"content":"x","overwrite":true}`)
	engine := policy.New()
	store := &grantMatchingStore{}
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-1", RunID: "run-1", ConversationID: "conv-1", CallID: "call-1",
		ToolID: "write_artifact", Status: domain.ApprovalPending,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
		Action: "Menimpa artifact", Resource: "artifact baru",
	}); err != nil {
		t.Fatal(err)
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	if err := coordinator.Resolve(ctx, "apr-1", domain.ApprovalAlways, args); err != nil {
		t.Fatalf("Resolve(always): %v", err)
	}
	waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	result, err := coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run-2", ConversationID: "conv-1", CallID: "call-2",
		ToolID: "write_artifact", Arguments: args,
	})
	if err != nil || !result.Allowed {
		t.Fatalf("grant did not match authorize lookup: %+v err %v", result, err)
	}
}

// Both bindings are re-verified at resolve time, not just when the card is
// created: a policy change invalidates an approval that is still pending.
func TestResolveRechecksPolicySnapshot(t *testing.T) {
	ctx := context.Background()
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	engine := policy.New()
	store := &approvalStoreFake{}
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-1", RunID: "run-1", Status: domain.ApprovalPending,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
	}); err != nil {
		t.Fatal(err)
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)

	engine.Version = "v2"
	if err := coordinator.Resolve(ctx, "apr-1", domain.ApprovalAllowOnce, args); !errors.Is(err, domain.ErrApprovalStale) {
		t.Fatalf("resolve under a changed policy snapshot = %v, want ErrApprovalStale", err)
	}
	if store.approval.Status != domain.ApprovalPending {
		t.Fatalf("stale decision was persisted: %+v", store.approval)
	}

	engine.Version = "v1"
	if err := coordinator.Resolve(ctx, "apr-1", domain.ApprovalAllowOnce, args); err != nil {
		t.Fatalf("resolve under the bound snapshot: %v", err)
	}
}
