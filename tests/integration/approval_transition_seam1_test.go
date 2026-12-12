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
	if _, err := svc.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments); err != nil {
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

	_, err = svc.ResolveApproval(ctx, approval.ID, domain.ApprovalDeny, approval.Arguments)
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
	_, err := svc.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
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

// A card hydrated after a restart belongs to an interrupted run with no waiter
// in memory. Resolving it records the decision and auto-resumes the root run
// as a new attempt (#230): the original row stays interrupted with
// run.interrupted as its last event, and the new attempt completes on its own
// stream.
func TestSeam1ResolvingInterruptedApprovalAutoResumes(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc1, store := newApprovalService(t, path, &twoTurnApprovalProvider{})
	h1, _, approval := startUntilApproval(t, svc1)
	originalID := h1.RunID

	svc2, _ := newApprovalServiceOnDB(t, path, &twoTurnApprovalProvider{}, false)
	if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
		t.Fatal(err)
	}
	handle, err := svc2.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval after restart: %v", err)
	}
	if handle == nil || handle.RunID == originalID {
		t.Fatalf("auto-resume handle = %+v, want a new attempt of %s", handle, originalID)
	}
	events := drain(t, handle)
	if !eventTypes(events)[domain.EventRunCompleted] {
		t.Fatalf("auto-resumed attempt did not complete: %+v", events)
	}
	run, err := store.GetRun(ctx, originalID)
	if err != nil || run.Status != domain.RunInterrupted {
		t.Fatalf("original run after resolving a hydrated card = %+v (err %v), want interrupted", run, err)
	}
	snapshot, err := svc2.GetRunSnapshot(ctx, originalID)
	if err != nil {
		t.Fatal(err)
	}
	last := snapshot.Events[len(snapshot.Events)-1]
	if last.Type != domain.EventRunInterrupted {
		t.Fatalf("last event of original after auto-resume = %q, want %q", last.Type, domain.EventRunInterrupted)
	}
	stored, err := store.GetApproval(ctx, approval.ID)
	if err != nil || stored.Decision != domain.ApprovalAllowOnce {
		t.Fatalf("persisted decision = %+v (err %v)", stored, err)
	}
}
