package runtime_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
)

// atomic274Store is a guarded in-memory ApprovalStore: only a pending card can
// be resolved, and decision+grant are applied under one lock (the in-memory
// analogue of the single SQLite transaction ticket #274 requires). hook, when
// set, runs at the point where the decision is about to be persisted — after
// any pre-decision side effects of the old sequencing — so a test can land a
// competing Cancel/Deny exactly in that window.
type atomic274Store struct {
	mu       sync.Mutex
	approval *domain.Approval
	grants   []*domain.PolicyGrant
	hook     func()
	grantErr error
}

func (s *atomic274Store) CreateApproval(_ context.Context, a *domain.Approval) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := *a
	s.approval = &cp
	return nil
}

func (s *atomic274Store) GetApproval(_ context.Context, _ string) (*domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.approval == nil {
		return nil, domain.ErrApprovalNotFound
	}
	cp := *s.approval
	return &cp, nil
}

func (s *atomic274Store) FindApproval(_ context.Context, runID, callID, argsHash, policyHash string) (*domain.Approval, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a := s.approval
	if a == nil || a.RunID != runID || a.CallID != callID || a.ArgsHash != argsHash || a.PolicyHash != policyHash {
		return nil, domain.ErrApprovalNotFound
	}
	cp := *a
	return &cp, nil
}

// ResolveApprovalWithGrant applies decision+grant under one lock, mirroring
// the single SQLite transaction: a hook landing a competing decision first
// makes the whole composite fail with neither effect applied.
func (s *atomic274Store) ResolveApprovalWithGrant(_ context.Context, _ string, decision string, at time.Time, g *domain.PolicyGrant) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hook != nil {
		h := s.hook
		s.hook = nil
		h()
	}
	if s.approval == nil || s.approval.Status != domain.ApprovalPending {
		return domain.ErrIllegalApprovalTransition
	}
	if s.grantErr != nil && g != nil {
		return s.grantErr
	}
	s.approval.Status = domain.ApprovalResolved
	s.approval.Decision = decision
	s.approval.ResolvedAt = &at
	if g != nil {
		s.grants = append(s.grants, g)
	}
	return nil
}

func (s *atomic274Store) SupersedeApproval(_ context.Context, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.approval == nil || s.approval.Status != domain.ApprovalPending {
		return domain.ErrIllegalApprovalTransition
	}
	s.approval.Status = domain.ApprovalSuperseded
	return nil
}

func (s *atomic274Store) HasGrant(_ context.Context, projectID, toolID, resourceHash, policyHash string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range s.grants {
		if g.ProjectID == projectID && g.ToolID == toolID && g.ResourceHash == resourceHash && g.PolicyHash == policyHash {
			return true, nil
		}
	}
	return false, nil
}

// supersede marks the stored card superseded (a Cancel winning the race). It
// is only used as a hook, which ResolveApproval/composite invoke under s.mu.
func (s *atomic274Store) supersede() {
	s.approval.Status = domain.ApprovalSuperseded
}

func seedAtomic274(t *testing.T, store *atomic274Store, toolID string, args json.RawMessage) (*policy.Engine, context.Context) {
	t.Helper()
	engine := policy.New()
	if err := store.CreateApproval(context.Background(), &domain.Approval{
		ID: "apr-274", RunID: "run-1", ConversationID: "conv-1", CallID: "call-1",
		ToolID: toolID, Mode: "chat", ProjectID: "p1", Status: domain.ApprovalPending,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
	}); err != nil {
		t.Fatal(err)
	}
	return engine, context.Background()
}

func TestAtomic274CancelBeforeAlwaysLeavesNoGrant(t *testing.T) {
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	store := &atomic274Store{}
	engine, ctx := seedAtomic274(t, store, "write_artifact", args)
	store.hook = store.supersede // Cancel lands while Resolve is in flight.
	coordinator := runtime.NewApprovalCoordinator(store, engine)

	if err := coordinator.Resolve(ctx, "apr-274", domain.ApprovalAlways, args); err == nil {
		t.Fatal("Resolve(always) after Cancel won the race = nil error, want rejection")
	}
	if len(store.grants) != 0 {
		t.Fatalf("orphan project grant(s) after rejected decision: %+v", store.grants)
	}
	if store.approval.Status == domain.ApprovalResolved {
		t.Fatalf("decision persisted despite Cancel: %+v", store.approval)
	}
}

func TestAtomic274DenyWinningRaceLeavesNoGrant(t *testing.T) {
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	store := &atomic274Store{}
	engine, ctx := seedAtomic274(t, store, "write_artifact", args)
	store.hook = func() { // Deny lands while the Always resolve is in flight.
		store.approval.Status = domain.ApprovalResolved
		store.approval.Decision = domain.ApprovalDeny
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)

	if err := coordinator.Resolve(ctx, "apr-274", domain.ApprovalAlways, args); err == nil {
		t.Fatal("losing Resolve(always) = nil error, want rejection")
	}
	if len(store.grants) != 0 {
		t.Fatalf("grant present although Deny won: %+v", store.grants)
	}
	if store.approval.Decision != domain.ApprovalDeny {
		t.Fatalf("winning decision overwritten: %+v", store.approval)
	}
}

func TestAtomic274ConcurrentDenyAndAlwaysSingleWinner(t *testing.T) {
	for range 20 {
		args := json.RawMessage(`{"name":"chart","overwrite":true}`)
		store := &atomic274Store{}
		engine, ctx := seedAtomic274(t, store, "write_artifact", args)
		coordinator := runtime.NewApprovalCoordinator(store, engine)

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, decision := range []string{domain.ApprovalDeny, domain.ApprovalAlways} {
			wg.Add(1)
			go func(i int, decision string) {
				defer wg.Done()
				errs[i] = coordinator.Resolve(ctx, "apr-274", decision, args)
			}(i, decision)
		}
		wg.Wait()

		alwaysWon := errs[1] == nil
		denyWon := errs[0] == nil
		if alwaysWon == denyWon {
			t.Fatalf("errs = %v, want exactly one winner", errs)
		}
		if alwaysWon && (len(store.grants) != 1 || store.approval.Decision != domain.ApprovalAlways) {
			t.Fatalf("Always won but grants=%d decision=%q", len(store.grants), store.approval.Decision)
		}
		if denyWon && (len(store.grants) != 0 || store.approval.Decision != domain.ApprovalDeny) {
			t.Fatalf("Deny won but grants=%d decision=%q; grant must exist iff Always persisted", len(store.grants), store.approval.Decision)
		}
	}
}

func TestAtomic274RejectedConversationAllowanceDoesNotBypass(t *testing.T) {
	args := json.RawMessage(`{"query":"current rules"}`)
	store := &atomic274Store{}
	engine, ctx := seedAtomic274(t, store, "websearch", args)
	store.hook = store.supersede // The allow_conversation decision loses the race.
	coordinator := runtime.NewApprovalCoordinator(store, engine)

	if err := coordinator.Resolve(ctx, "apr-274", domain.ApprovalAllowConversation, args); err == nil {
		t.Fatal("Resolve(allow_conversation) after Cancel won = nil error, want rejection")
	}
	waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	result, err := coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run-2", ConversationID: "conv-1", CallID: "call-2", ToolID: "websearch", Arguments: args,
	})
	if err == nil || result.Allowed {
		t.Fatalf("next websearch bypassed approval after rejected allowance: %+v err %v", result, err)
	}
}

func TestAtomic274GrantWriteFailureKeepsCardPending(t *testing.T) {
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	store := &atomic274Store{grantErr: errors.New("grant write failed")}
	engine, ctx := seedAtomic274(t, store, "write_artifact", args)
	coordinator := runtime.NewApprovalCoordinator(store, engine)

	if err := coordinator.Resolve(ctx, "apr-274", domain.ApprovalAlways, args); err == nil {
		t.Fatal("Resolve(always) with failing grant write = nil error")
	}
	if store.approval.Status != domain.ApprovalPending || store.approval.Decision != "" {
		t.Fatalf("card changed after grant failure: %+v, want still pending", store.approval)
	}
	if len(store.grants) != 0 {
		t.Fatalf("grant recorded despite write failure: %+v", store.grants)
	}
}

func TestAtomic274AlwaysGrantOnlyMatchesSameToolAndResource(t *testing.T) {
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	store := &atomic274Store{}
	engine, ctx := seedAtomic274(t, store, "write_artifact", args)
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	if err := coordinator.Resolve(ctx, "apr-274", domain.ApprovalAlways, args); err != nil {
		t.Fatalf("Resolve(always): %v", err)
	}
	if len(store.grants) != 1 {
		t.Fatalf("grants = %d, want 1", len(store.grants))
	}
	g := store.grants[0]
	if ok, _ := store.HasGrant(ctx, "p1", "write_artifact", g.ResourceHash, g.PolicyHash); !ok {
		t.Fatal("grant does not match its own tool+resource+policy")
	}
	if ok, _ := store.HasGrant(ctx, "p1", "other_tool", g.ResourceHash, g.PolicyHash); ok {
		t.Fatal("grant matched a different tool")
	}
	if ok, _ := store.HasGrant(ctx, "p1", "write_artifact", "different-hash", g.PolicyHash); ok {
		t.Fatal("grant matched a different resource hash")
	}

	// Same tool+resource still authorizes without a new card...
	result, err := coordinator.Authorize(ctx, runtime.ApprovalRequest{
		RunID: "run-2", ConversationID: "conv-1", CallID: "call-2", ToolID: "write_artifact",
		Mode: "chat", ProjectID: "p1", Arguments: args,
	})
	if err != nil || !result.Allowed {
		t.Fatalf("same tool+resource not authorized by grant: %+v err %v", result, err)
	}
	// ...but a different resource asks again.
	other := json.RawMessage(`{"name":"other","overwrite":true}`)
	waitCtx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	result, err = coordinator.Authorize(waitCtx, runtime.ApprovalRequest{
		RunID: "run-3", ConversationID: "conv-1", CallID: "call-3", ToolID: "write_artifact",
		Mode: "chat", ProjectID: "p1", Arguments: other,
	})
	if err == nil || result.Allowed {
		t.Fatalf("different resource authorized without approval: %+v err %v", result, err)
	}
}

// TestAtomic274SQLiteGrantFailureRollsBackDecision is the T5 proof on real
// SQLite: a trigger makes every policy_grants INSERT fail, so the Always
// decision must roll back with it and the card must stay pending.
func TestAtomic274SQLiteGrantFailureRollsBackDecision(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	ctx := t.Context()
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Atomic", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateRun(ctx, &domain.Run{ID: "r1", ConversationID: "c1", Status: domain.RunAwaitingApproval, StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	engine := policy.New()
	args := json.RawMessage(`{"name":"chart","overwrite":true}`)
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-sqlite-274", RunID: "r1", ConversationID: "c1", CallID: "call-1",
		ToolID: "write_artifact", Mode: "chat", ProjectID: "p1", Status: domain.ApprovalPending,
		Arguments: args, ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash, CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `CREATE TRIGGER fail_policy_grant_274 BEFORE INSERT ON policy_grants BEGIN SELECT RAISE(ABORT, 'grant write failed (274)'); END`); err != nil {
		t.Fatal(err)
	}

	coordinator := runtime.NewApprovalCoordinator(store, engine)
	if err := coordinator.Resolve(ctx, "apr-sqlite-274", domain.ApprovalAlways, args); err == nil {
		t.Fatal("Resolve(always) with failing grant INSERT = nil error")
	}
	after, err := store.GetApproval(ctx, "apr-sqlite-274")
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != domain.ApprovalPending || after.Decision != "" {
		t.Fatalf("card = %+v after grant failure, want still pending with no decision", after)
	}
	var grants int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM policy_grants`).Scan(&grants); err != nil {
		t.Fatal(err)
	}
	if grants != 0 {
		t.Fatalf("policy_grants rows = %d, want 0", grants)
	}
	_ = sql.ErrNoRows // keep database/sql import if trigger path changes
}
