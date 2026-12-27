package repositories_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func grant274(id string) *domain.PolicyGrant {
	return &domain.PolicyGrant{
		ID: id, ProjectID: "p1", ToolID: "write_artifact",
		ResourceHash: "res-chart", PolicyHash: "pol-v1", CreatedAt: time.Now(),
	}
}

// Ticket #274, repository seam on real SQLite: an "always" decision and its
// project grant commit together, and only together.
func TestResolveApprovalWithGrantIsAtomic(t *testing.T) {
	ctx := t.Context()

	t.Run("always commits decision and grant together", func(t *testing.T) {
		store, a := seedGuardApproval(t, "apr-atom-ok", "call-atom-ok")
		at := time.Now()
		if err := store.ResolveApprovalWithGrant(ctx, a.ID, domain.ApprovalAlways, at, grant274("grant-ok")); err != nil {
			t.Fatal(err)
		}
		got, err := store.GetApproval(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != domain.ApprovalResolved || got.Decision != domain.ApprovalAlways {
			t.Fatalf("approval = %+v", got)
		}
		ok, err := store.HasGrant(ctx, "p1", "write_artifact", "res-chart", "pol-v1")
		if err != nil || !ok {
			t.Fatalf("HasGrant = %v, %v; want committed grant", ok, err)
		}
	})

	t.Run("superseded card rejects decision and leaves no grant", func(t *testing.T) {
		store, a := seedGuardApproval(t, "apr-atom-cancel", "call-atom-cancel")
		if err := store.SupersedeApproval(ctx, a.ID); err != nil {
			t.Fatal(err)
		}
		err := store.ResolveApprovalWithGrant(ctx, a.ID, domain.ApprovalAlways, time.Now(), grant274("grant-cancel"))
		if !errors.Is(err, domain.ErrIllegalApprovalTransition) {
			t.Fatalf("resolve of superseded = %v, want ErrIllegalApprovalTransition", err)
		}
		got, _ := store.GetApproval(ctx, a.ID)
		if got.Status != domain.ApprovalSuperseded {
			t.Fatalf("approval = %+v, want superseded unchanged", got)
		}
		if ok, _ := store.HasGrant(ctx, "p1", "write_artifact", "res-chart", "pol-v1"); ok {
			t.Fatal("orphan grant after rejected decision")
		}
	})

	t.Run("second decision cannot add a grant", func(t *testing.T) {
		store, a := seedGuardApproval(t, "apr-atom-deny", "call-atom-deny")
		if err := store.ResolveApprovalWithGrant(ctx, a.ID, domain.ApprovalDeny, time.Now(), nil); err != nil {
			t.Fatal(err)
		}
		err := store.ResolveApprovalWithGrant(ctx, a.ID, domain.ApprovalAlways, time.Now(), grant274("grant-late"))
		if !errors.Is(err, domain.ErrIllegalApprovalTransition) {
			t.Fatalf("second resolve = %v, want ErrIllegalApprovalTransition", err)
		}
		got, _ := store.GetApproval(ctx, a.ID)
		if got.Decision != domain.ApprovalDeny {
			t.Fatalf("approval = %+v, want winning deny intact", got)
		}
		if ok, _ := store.HasGrant(ctx, "p1", "write_artifact", "res-chart", "pol-v1"); ok {
			t.Fatal("grant present although Always lost")
		}
	})

	t.Run("failing grant INSERT rolls the decision back", func(t *testing.T) {
		db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if err := migrations.Migrate(db); err != nil {
			t.Fatal(err)
		}
		store := repositories.New(db)
		_, a := seedGuardApprovalOn(t, store)
		if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_policy_grant_274 BEFORE INSERT ON policy_grants BEGIN SELECT RAISE(ABORT, 'grant write failed (274)'); END`); err != nil {
			t.Fatal(err)
		}
		if err := store.ResolveApprovalWithGrant(ctx, a.ID, domain.ApprovalAlways, time.Now(), grant274("grant-fail")); err == nil {
			t.Fatal("ResolveApprovalWithGrant with failing grant INSERT = nil error")
		}
		got, err := store.GetApproval(ctx, a.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != domain.ApprovalPending || got.Decision != "" {
			t.Fatalf("approval = %+v after grant failure, want still pending", got)
		}
		var grants int
		if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM policy_grants`).Scan(&grants); err != nil {
			t.Fatal(err)
		}
		if grants != 0 {
			t.Fatalf("policy_grants rows = %d, want 0", grants)
		}
	})
}

// seedGuardApprovalOn seeds the same p1/c1/r1 chain as seedGuardApproval but
// on a caller-owned store, so the test can install a failing trigger on its db.
func seedGuardApprovalOn(t *testing.T, store *repositories.Store) (*repositories.Store, *domain.Approval) {
	t.Helper()
	ctx := t.Context()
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
		ID: "apr-atom-fail", RunID: "r1", ConversationID: "c1", CallID: "call-atom-fail",
		ToolID: "write_artifact", Mode: "chat", ProjectID: "p1",
		Status: domain.ApprovalPending, Arguments: []byte(`{"name":"chart","overwrite":true}`),
		ArgsHash: "args-apr-atom-fail", PolicyHash: "pol-v1", CreatedAt: now,
	}
	if err := store.CreateApproval(ctx, a); err != nil {
		t.Fatal(err)
	}
	return store, a
}
