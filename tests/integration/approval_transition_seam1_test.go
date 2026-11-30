package integration_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
)

// A first decision is final: a stale UI that sends a second answer cannot
// overwrite the stored decision or reopen the run that already finished.
func TestSeam1SecondApprovalDecisionIsRejected(t *testing.T) {
	ctx := context.Background()
	svc, store := newApprovalService(t, filepath.Join(t.TempDir(), "sasmita.db"), &approvalProvider{})
	h, _, approval := startUntilApproval(t, svc)
	if err := svc.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments); err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	if !eventTypes(events)[domain.EventRunCompleted] {
		t.Fatalf("run did not complete after the first decision: %+v", events)
	}
	run, err := store.GetRun(ctx, h.RunID)
	if err != nil || run.Status != domain.RunCompleted {
		t.Fatalf("run status = %+v (err %v), want completed", run, err)
	}

	err = svc.ResolveApproval(ctx, approval.ID, domain.ApprovalDeny, approval.Arguments)
	if !errors.Is(err, domain.ErrApprovalResolved) && !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second decision = %v, want a rejected transition", err)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.ApprovalResolved || stored.Decision != domain.ApprovalAllowOnce {
		t.Fatalf("first decision was overwritten: %+v", stored)
	}
}

// Superseding a pending card makes it unusable through the appsvc seam too;
// the run stays paused instead of executing on a card the user never saw.
func TestSeam1SupersededApprovalCannotBeResolved(t *testing.T) {
	ctx := context.Background()
	svc, store := newApprovalService(t, filepath.Join(t.TempDir(), "sasmita.db"), &approvalProvider{})
	h, _, approval := startUntilApproval(t, svc)
	defer h.Abort()

	if err := store.SupersedeApproval(ctx, approval.ID); err != nil {
		t.Fatal(err)
	}
	err := svc.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if !errors.Is(err, domain.ErrApprovalResolved) && !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("resolve of superseded approval = %v, want a rejected transition", err)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Status != domain.ApprovalSuperseded || stored.Decision != "" {
		t.Fatalf("superseded approval changed: %+v", stored)
	}
	run, err := store.GetRun(ctx, h.RunID)
	if err != nil || run.Status != domain.RunAwaitingApproval {
		t.Fatalf("run left the waiting state without a decision: %+v (err %v)", run, err)
	}
}
