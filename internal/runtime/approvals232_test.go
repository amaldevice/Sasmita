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

// ACP approval reuse needs proof: same provider session (+ call, tool, exact
// args, policy via the existing binding). A different session must open a new
// card even when call id/args/policy collide.
func TestACPApprovalReuseRequiresSameProviderSession232(t *testing.T) {
	ctx := context.Background()
	args := json.RawMessage(`{"cmd":"ls"}`)
	store := newPolicyChangeStore229()
	coord := runtime.NewApprovalCoordinator(store, policy.New())
	req := func(sess string, onPending func(*domain.Approval) error) runtime.ApprovalRequest {
		return runtime.ApprovalRequest{
			RunID: "root-1", CheckpointID: "root-1", ConversationID: "c1",
			CallID: "ext-1", ToolID: "acp:shell", Arguments: args,
			Source: "acp", PermissionProfile: "acp", ProviderSessionID: sess, AttemptID: "a1", OnPending: onPending,
		}
	}
	// First ask: create + resolve allow.
	done := make(chan runtime.ApprovalResult, 1)
	var first *domain.Approval
	go func() {
		r, _ := coord.Authorize(ctx, req("sess-1", func(a *domain.Approval) error { first = a; return nil }))
		done <- r
	}()
	deadline := time.Now().Add(5 * time.Second)
	for first == nil {
		if time.Now().After(deadline) {
			t.Fatal("no first card")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := coord.Resolve(ctx, first.ID, domain.ApprovalAllowOnce, args); err != nil {
		t.Fatal(err)
	}
	if r := <-done; !r.Allowed {
		t.Fatalf("first result %+v want allowed", r)
	}

	// Same session: reused without a new card.
	r2, err := coord.Authorize(ctx, req("sess-1", func(a *domain.Approval) error { t.Fatalf("same-session reuse opened new card %s", a.ID); return nil }))
	if err != nil || !r2.Allowed || r2.ApprovalID != first.ID {
		t.Fatalf("same session = %+v err=%v want reuse of %s", r2, err, first.ID)
	}

	// Different session: must NOT reuse; a fresh card is shown.
	var second *domain.Approval
	waitCtx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	_, _ = coord.Authorize(waitCtx, req("sess-2", func(a *domain.Approval) error { second = a; return nil }))
	if second == nil || second.ID == first.ID {
		t.Fatalf("different session reused old approval: %+v want new card", second)
	}
	if second.ProviderSessionID != "sess-2" {
		t.Fatalf("new card session=%q want sess-2", second.ProviderSessionID)
	}
}
