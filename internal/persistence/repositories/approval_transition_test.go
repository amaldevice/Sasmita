package repositories_test

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// seedGuardApproval creates one pending approval with the exact binding the
// unique index expects. Every case below uses its own SQLite file, so IDs can
// stay stable and readable.
func seedGuardApproval(t *testing.T, id, callID string) (*repositories.Store, *domain.Approval) {
	t.Helper()
	ctx := t.Context()
	store := newStore(t, filepath.Join(t.TempDir(), "sasmita.db"))
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Guard", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateRun(ctx, &domain.Run{ID: "r1", ConversationID: "c1", Status: domain.RunAwaitingApproval, StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	a := &domain.Approval{
		ID: id, RunID: "r1", ConversationID: "c1", CallID: callID,
		ToolID: "write_artifact", Mode: "chat", ProjectID: "p1",
		Status: domain.ApprovalPending, Arguments: json.RawMessage(`{"name":"chart","overwrite":true}`),
		ArgsHash: "args-" + id, PolicyHash: "pol-v1", CreatedAt: now,
	}
	if err := store.CreateApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	return store, a
}

func TestCreateApprovalRejectsUnknownStatusAndDecision(t *testing.T) {
	ctx := t.Context()
	store, a := seedGuardApproval(t, "apr-create", "call-create")

	bad := *a
	bad.ID, bad.CallID, bad.ArgsHash = "apr-bad-status", "call-bad-status", "args-bad-status"
	bad.Status = "bogus"
	if err := store.CreateApproval(ctx, &bad); err == nil {
		t.Fatal("unknown status was persisted")
	}

	bad = *a
	bad.ID, bad.CallID, bad.ArgsHash = "apr-bad-decision", "call-bad-decision", "args-bad-decision"
	bad.Decision = "allow_forever"
	if err := store.CreateApproval(ctx, &bad); !errors.Is(err, domain.ErrInvalidDecision) {
		t.Fatalf("unknown decision = %v, want ErrInvalidDecision", err)
	}
}

func TestResolveApprovalPersistsFirstDecisionOnly(t *testing.T) {
	ctx := t.Context()
	store, a := seedGuardApproval(t, "apr-resolve", "call-resolve")
	first := time.Now().UTC().Truncate(time.Second)
	if err := store.ResolveApproval(ctx, a.ID, domain.ApprovalResolved, domain.ApprovalAllowOnce, first); err != nil {
		t.Fatal(err)
	}
	resolved, err := store.GetApproval(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.Status != domain.ApprovalResolved || resolved.Decision != domain.ApprovalAllowOnce || resolved.ResolvedAt == nil {
		t.Fatalf("resolved approval = %+v", resolved)
	}

	second := first.Add(time.Hour)
	if err := store.ResolveApproval(ctx, a.ID, domain.ApprovalResolved, domain.ApprovalDeny, second); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second resolve = %v, want ErrIllegalTransition", err)
	}
	after, err := store.GetApproval(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Decision != domain.ApprovalAllowOnce || after.ResolvedAt == nil || !after.ResolvedAt.Equal(first) {
		t.Fatalf("first decision was overwritten: %+v", after)
	}
}

func TestSupersedeApprovalFollowsTheSharedGuard(t *testing.T) {
	ctx := t.Context()
	store, pending := seedGuardApproval(t, "apr-sup-pending", "call-sup-pending")
	if err := store.SupersedeApproval(ctx, pending.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.ResolveApproval(ctx, pending.ID, domain.ApprovalResolved, domain.ApprovalAllowOnce, time.Now()); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("resolve of superseded approval = %v, want ErrIllegalTransition", err)
	}
	if err := store.SupersedeApproval(ctx, pending.ID); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second supersede = %v, want ErrIllegalTransition", err)
	}

	// Resolved is terminal too: a resumed allow_conversation card is left
	// intact, with its decision and resolved_at, while the runtime opens a new
	// card instead of overwriting it.
	store, resolved := seedGuardApproval(t, "apr-sup-resolved", "call-sup-resolved")
	stamp := time.Now().UTC().Truncate(time.Second)
	if err := store.ResolveApproval(ctx, resolved.ID, domain.ApprovalResolved, domain.ApprovalAllowConversation, stamp); err != nil {
		t.Fatal(err)
	}
	if err := store.SupersedeApproval(ctx, resolved.ID); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("supersede of resolved approval = %v, want ErrIllegalTransition", err)
	}
	if err := store.TransitionApproval(ctx, resolved.ID, domain.ApprovalStatusSuperseded, "", nil); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("resolved -> superseded = %v, want ErrIllegalTransition", err)
	}
	if err := store.ResolveApproval(ctx, resolved.ID, domain.ApprovalResolved, domain.ApprovalDeny, stamp.Add(time.Hour)); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second resolve = %v, want ErrIllegalTransition", err)
	}
	after, err := store.GetApproval(ctx, resolved.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != domain.ApprovalResolved || after.Decision != domain.ApprovalAllowConversation ||
		after.ResolvedAt == nil || !after.ResolvedAt.Equal(stamp) {
		t.Fatalf("resolved approval changed: %+v", after)
	}
}

func TestTransitionApprovalRejectsInvalidDecision(t *testing.T) {
	ctx := t.Context()
	store, a := seedGuardApproval(t, "apr-transition", "call-transition")
	now := time.Now()
	err := store.TransitionApproval(ctx, a.ID, domain.ApprovalStatusResolved, domain.ApprovalDecision("allow_forever"), &now)
	if !errors.Is(err, domain.ErrInvalidDecision) {
		t.Fatalf("invalid decision = %v, want ErrInvalidDecision", err)
	}
	after, err := store.GetApproval(ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != domain.ApprovalPending {
		t.Fatalf("invalid transition changed status: %+v", after)
	}
}
