package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

var fullGuarantee232 = model.ACPContinuationGuarantee{
	StableContinuationIdentity: true, CursorToken: true,
	RestoresAgentAndToolState: true, TerminalStatusConfirmation: true,
}

type fakeACP232 struct {
	mu               sync.Mutex
	guarantee        model.ACPContinuationGuarantee
	calls            int
	blockFirst       bool
	staleScript      bool
	approvalMode     bool
	failContinuation bool
	continuations    []model.ACPContinuationRequest
	verdicts         []bool
	release          chan struct{}
	relOnce          sync.Once
}

func newFakeACP232(g model.ACPContinuationGuarantee) *fakeACP232 {
	return &fakeACP232{guarantee: g, release: make(chan struct{})}
}
func (p *fakeACP232) Name() string                                             { return "acp:fake232" }
func (p *fakeACP232) ProviderKind() string                                     { return model.ProviderACP }
func (p *fakeACP232) ACPContinuationGuarantee() model.ACPContinuationGuarantee { return p.guarantee }
func (p *fakeACP232) releaseAll()                                              { p.relOnce.Do(func() { close(p.release) }) }
func (p *fakeACP232) callsCount() int                                          { p.mu.Lock(); defer p.mu.Unlock(); return p.calls }
func (p *fakeACP232) toolEv(req model.StreamRequest, seq int64, callID, sess, attempt string) model.StreamEvent {
	return model.StreamEvent{Kind: model.EventToolObserved, ProviderSessionID: sess, AttemptID: attempt,
		ContinuationRef: "cont-1", ToolCall: &model.ToolCall{ID: callID, Name: "acp:shell",
			Input: json.RawMessage(`{"cmd":"ls"}`), ProviderSessionID: sess, AttemptID: attempt,
			Seq: seq, HasSeq: true, SeqGuaranteed: true, Cursor: fmt.Sprintf("cur-%d", seq), ContinuationRef: "cont-1"}}
}

func (p *fakeACP232) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	p.calls++
	call := p.calls
	if req.Continuation != nil {
		p.continuations = append(p.continuations, *req.Continuation)
	}
	blockFirst, stale, approvalMode, failCont := p.blockFirst, p.staleScript, p.approvalMode, p.failContinuation
	p.mu.Unlock()
	if req.Continuation != nil && failCont {
		return errors.New("provider cannot restore agent state")
	}
	if approvalMode && req.ApprovalBroker != nil {
		v := req.ApprovalBroker.RequestApproval(ctx, model.ToolApprovalRequest{
			CallID: "ext-1", ToolID: "acp:shell", Arguments: json.RawMessage(`{"cmd":"ls"}`),
			ProviderSessionID: "sess-1", AttemptID: req.RunID})
		p.mu.Lock()
		p.verdicts = append(p.verdicts, v.Allowed)
		p.mu.Unlock()
	}
	if stale {
		emit(p.toolEv(req, 2, "ext-2", "sess-1", req.RunID))
		emit(p.toolEv(req, 2, "ext-2", "sess-1", req.RunID))        // duplicate seq
		emit(p.toolEv(req, 99, "ext-9", "sess-old", req.RunID))     // stale session
		emit(p.toolEv(req, 100, "ext-10", "sess-1", "attempt-old")) // stale attempt
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "done"})
		return nil
	}
	emit(p.toolEv(req, 1, "ext-1", "sess-1", req.RunID))
	if blockFirst && call == 1 && req.Continuation == nil {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "partial "})
		select {
		case <-p.release:
		case <-ctx.Done():
		}
		return ctx.Err()
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "continued answer"})
	return nil
}
func (p *fakeACP232) ListModels(context.Context) ([]model.ModelInfo, error) {
	return []model.ModelInfo{{ID: "fake"}}, nil
}

// startBlocked232 starts a run whose fake blocks after a tool observation,
// waits for the separate ACP checkpoint, then "restarts" on a new service
// over the same DB and recovers it to interrupted.
func startBlocked232(t *testing.T, fake *fakeACP232) (rootID, path string, store interface {
	GetRun(context.Context, string) (*domain.Run, error)
	ListMessages(context.Context, string, int) ([]domain.Message, error)
	LoadCheckpoint(context.Context, string) ([]byte, bool, error)
}) {
	t.Helper()
	ctx := context.Background()
	path = filepath.Join(t.TempDir(), "sasmita.db")
	fake.blockFirst = true
	svc1, st := newApprovalService(t, path, fake)
	h, err := svc1.StartRun(ctx, domain.StartRunRequest{ConversationID: "c1", Text: "jalankan", ModelRef: "fake", ModeID: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		_, ok, _ := st.LoadCheckpoint(ctx, domain.ACPCheckpointKey(h.RunID))
		if ok {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ACP checkpoint never written")
		}
		time.Sleep(10 * time.Millisecond)
	}
	svc2, _ := newApprovalServiceOnDB(t, path, fake, false)
	if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
		t.Fatal(err)
	}
	_ = svc1.CancelRun(ctx, h.RunID)
	fake.releaseAll()
	run, err := st.GetRun(ctx, h.RunID)
	if err != nil || run.Status != domain.RunInterrupted {
		t.Fatalf("after restart run=%+v err=%v want interrupted", run, err)
	}
	return h.RunID, path, st
}

func loadACP232(t *testing.T, store interface {
	LoadCheckpoint(context.Context, string) ([]byte, bool, error)
}, rootID string) domain.ACPCheckpoint {
	t.Helper()
	raw, ok, err := store.LoadCheckpoint(context.Background(), domain.ACPCheckpointKey(rootID))
	if err != nil || !ok {
		t.Fatalf("acp checkpoint missing ok=%v err=%v", ok, err)
	}
	var ck domain.ACPCheckpoint
	if err := json.Unmarshal(raw, &ck); err != nil {
		t.Fatal(err)
	}
	return ck
}

func TestACP232AbsentCapabilityNoReplay(t *testing.T) {
	ctx := context.Background()
	fake := newFakeACP232(model.ACPContinuationGuarantee{}) // session ID alone is not enough
	rootID, _, store := startBlocked232(t, fake)
	ck := loadACP232(t, store, rootID)
	if len(ck.Observations) != 1 || ck.Observations[0].Outcome != domain.ACPOutcomeUnknown {
		t.Fatalf("observations = %+v, want one outcome_unknown", ck.Observations)
	}
	obs := ck.Observations[0]
	if obs.ProviderSessionID != "sess-1" || obs.ExternalCallID != "ext-1" || obs.ToolID != "acp:shell" || !strings.Contains(string(obs.Arguments), "ls") || obs.ObservedAt.IsZero() {
		t.Fatalf("observation not bound: %+v", obs)
	}
	svc2runs, err := store.GetRun(ctx, rootID)
	if err != nil || svc2runs.ProviderKind != "acp" || svc2runs.Continuable {
		t.Fatalf("run record = %+v err=%v, want providerKind=acp continuable=false", svc2runs, err)
	}
	// Resume via a fresh service on same DB is covered by gate in ResumeRun;
	// use the store's service through a new svc on same path is cumbersome here,
	// so assert via gateway below in dedicated test using ListRuns enrichment.
	_ = fake
}

func TestACP232ResumeGateAndContinuation(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name      string
		guarantee model.ACPContinuationGuarantee
		wantErr   bool
		fail      bool
	}{
		{"absent capability", model.ACPContinuationGuarantee{}, true, false},
		{"session id alone insufficient", model.ACPContinuationGuarantee{StableContinuationIdentity: true, CursorToken: true, RestoresAgentAndToolState: true}, true, false},
		{"valid continuation", fullGuarantee232, false, false},
		{"continuation failure without replay", fullGuarantee232, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fake := newFakeACP232(tc.guarantee)
			fake.failContinuation = tc.fail
			path := filepath.Join(t.TempDir(), "sasmita.db")
			svc1, store := newApprovalService(t, path, fake)
			fake.blockFirst = true
			h, err := svc1.StartRun(ctx, domain.StartRunRequest{ConversationID: "c1", Text: "jalankan", ModelRef: "fake", ModeID: "chat"})
			if err != nil {
				t.Fatal(err)
			}
			rootID := h.RunID
			deadline := time.Now().Add(10 * time.Second)
			for {
				if _, ok, _ := store.LoadCheckpoint(ctx, domain.ACPCheckpointKey(rootID)); ok {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("no acp checkpoint")
				}
				time.Sleep(10 * time.Millisecond)
			}
			svc2, _ := newApprovalServiceOnDB(t, path, fake, false)
			if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
				t.Fatal(err)
			}
			_ = svc1.CancelRun(ctx, rootID)
			fake.releaseAll()
			before := fake.callsCount()
			handle, err := svc2.ResumeRun(ctx, rootID)
			if tc.wantErr {
				if !errors.Is(err, domain.ErrACPNotContinuable) {
					t.Fatalf("ResumeRun err=%v want ErrACPNotContinuable", err)
				}
				if fake.callsCount() != before {
					t.Fatalf("provider called for refused resume: %d -> %d (replay!)", before, fake.callsCount())
				}
				runs, _ := svc2.ListRuns(ctx, "c1")
				if len(runs) != 1 || runs[0].Status != domain.RunInterrupted || runs[0].ProviderKind != "acp" || runs[0].Continuable {
					t.Fatalf("runs=%+v want single interrupted acp non-continuable", runs)
				}
				// New user message starts NEW run with uncertainty note, no raw replay.
				h2, err := svc2.StartRun(ctx, domain.StartRunRequest{ConversationID: "c1", Text: "lanjutkan dengan aman", ModelRef: "fake", ModeID: "chat"})
				if err != nil {
					t.Fatal(err)
				}
				drain(t, h2)
				msgs, _ := store.ListMessages(ctx, "c1", 0)
				found := false
				for _, m := range msgs {
					for _, p := range m.Content {
						if p.Type == "context_note" && strings.Contains(p.Text, "outcome_unknown") {
							found = true
						}
						if p.Type == "tool_result" {
							t.Fatalf("raw ACP replayed as native tool_result: %+v", m)
						}
					}
				}
				if !found {
					t.Fatalf("no uncertainty context note in %+v", msgs)
				}
				nr, _ := store.GetRun(ctx, h2.RunID)
				if nr.OriginalRunID != "" {
					t.Fatalf("new message run OriginalRunID=%q want new root", nr.OriginalRunID)
				}
				return
			}
			if err != nil {
				t.Fatalf("ResumeRun: %v", err)
			}
			events := drain(t, handle)
			last := events[len(events)-1].Type
			fake.mu.Lock()
			conts := append([]model.ACPContinuationRequest(nil), fake.continuations...)
			fake.mu.Unlock()
			// Finding 3: the continuation carries the provider cursor from
			// the interrupted stream (seq 1 → cur-1), not just session+ref.
			if len(conts) != 1 || conts[0].ProviderSessionID != "sess-1" || conts[0].ContinuationRef != "cont-1" || conts[0].Cursor != "cur-1" {
				t.Fatalf("continuations=%+v want one bound to sess-1/cont-1/cursor cur-1 (no fresh replay)", conts)
			}
			root, _ := store.GetRun(ctx, rootID)
			attempt, _ := store.GetRun(ctx, handle.RunID)
			if root.Status != domain.RunInterrupted {
				t.Fatalf("original status=%s want interrupted (append-only distinct)", root.Status)
			}
			if attempt.OriginalRunID != rootID {
				t.Fatalf("attempt OriginalRunID=%q want %s", attempt.OriginalRunID, rootID)
			}
			// Finding 9: at terminal the ACP blob is deleted; observations
			// survive as persisted tool.* run events instead.
			if _, ok, _ := store.LoadCheckpoint(ctx, domain.ACPCheckpointKey(rootID)); ok {
				t.Fatal("acp checkpoint blob retained after terminal continuation attempt")
			}
			sawObservation := false
			for _, ev := range events {
				if ev.Type == domain.EventToolExecuted {
					sawObservation = true
				}
			}
			if !tc.fail && !sawObservation {
				t.Fatalf("no auditable tool observation event after continuation: %+v", events)
			}
			if tc.fail {
				if last != domain.EventRunFailed || attempt.Status != domain.RunFailed {
					t.Fatalf("continuation failure terminal=%s attempt=%s want failed", last, attempt.Status)
				}
				msgs, _ := store.ListMessages(ctx, "c1", 0)
				for _, m := range msgs {
					for _, p := range m.Content {
						if p.Type == "tool_result" {
							t.Fatal("synthetic native tool_result on continuation failure")
						}
					}
				}
			} else {
				if last != domain.EventRunCompleted || attempt.Status != domain.RunCompleted {
					t.Fatalf("valid continuation terminal=%s attempt=%s want completed", last, attempt.Status)
				}
			}
		})
	}
}

func TestACP232StaleDuplicateAuditable(t *testing.T) {
	ctx := context.Background()
	fake := newFakeACP232(fullGuarantee232)
	fake.staleScript = true
	svc, store := newApprovalService(t, filepath.Join(t.TempDir(), "sasmita.db"), fake)
	h, err := svc.StartRun(ctx, domain.StartRunRequest{ConversationID: "c1", Text: "hi", ModelRef: "fake", ModeID: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	var stale, active int
	for _, ev := range events {
		if ev.Type != domain.EventToolExecuted {
			continue
		}
		var p domain.ToolPayload
		_ = json.Unmarshal(ev.Payload, &p)
		if p.Stale {
			stale++
		} else {
			active++
		}
	}
	if active != 1 || stale != 3 {
		t.Fatalf("active=%d stale=%d want 1/3 events=%+v", active, stale, events)
	}
	// Finding 9: the run completed, so the ACP blob (raw arguments included)
	// is deleted; the 4 observations (1 active + 3 stale) remain auditable
	// in the persisted tool.* run events asserted above.
	if _, ok, _ := store.LoadCheckpoint(ctx, domain.ACPCheckpointKey(h.RunID)); ok {
		t.Fatal("acp checkpoint blob retained after completed run")
	}
	sawSeq2 := false
	var auditable int
	for _, ev := range events {
		if ev.Type != domain.EventToolExecuted {
			continue
		}
		auditable++
		var p domain.ToolPayload
		_ = json.Unmarshal(ev.Payload, &p)
		if p.Seq != nil && *p.Seq == 2 && !p.Stale {
			sawSeq2 = true
		}
	}
	if auditable != 4 {
		t.Fatalf("auditable observation events=%d want 4 incl stale", auditable)
	}
	if !sawSeq2 {
		t.Fatalf("no active seq=2 observation event (stale 99/100 must not advance): %+v", events)
	}
	// Separate ACP checkpoint: native checkpoint must not carry a native turn.
	if _, ok, _ := store.LoadCheckpoint(ctx, "approval."+h.RunID); ok {
		raw, _, _ := store.LoadCheckpoint(ctx, "approval."+h.RunID)
		if strings.Contains(string(raw), `"turn":{"assistantBlocks"`) {
			t.Fatalf("native checkpoint imposed on ACP: %s", raw)
		}
	}
	_ = ctx
}

func TestACP232PendingApprovalOnRestartCannotExecute(t *testing.T) {
	ctx := context.Background()
	fake := newFakeACP232(model.ACPContinuationGuarantee{})
	fake.approvalMode = true
	path := filepath.Join(t.TempDir(), "sasmita.db")
	svc1, store := newApprovalService(t, path, fake)
	h, err := svc1.StartRun(ctx, domain.StartRunRequest{ConversationID: "c1", Text: "jalankan", ModelRef: "fake", ModeID: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	var approval *domain.Approval
	deadline := time.Now().Add(10 * time.Second)
	for approval == nil {
		all, _ := store.ListApprovals(ctx, "c1")
		for i := range all {
			if all[i].Status == domain.ApprovalPending {
				approval = &all[i]
			}
		}
		if time.Now().After(deadline) {
			t.Fatal("no pending ACP approval")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if approval.ProviderSessionID != "sess-1" {
		t.Fatalf("approval session=%q want sess-1", approval.ProviderSessionID)
	}
	svc2, _ := newApprovalServiceOnDB(t, path, fake, false)
	if _, err := svc2.RecoverStaleRuns(ctx); err != nil {
		t.Fatal(err)
	}
	before := fake.callsCount()
	handle, err := svc2.ResolveApproval(ctx, approval.ID, domain.ApprovalAllowOnce, approval.Arguments)
	if err != nil {
		t.Fatalf("ResolveApproval: %v", err)
	}
	if handle != nil {
		t.Fatalf("ACP pending approval at restart auto-resumed %s, want nil (cannot execute against new agent)", handle.RunID)
	}
	if fake.callsCount() != before {
		t.Fatalf("provider called after restart resolve: replay against new agent")
	}
	runs, _ := svc2.ListRuns(ctx, "c1")
	if len(runs) != 1 || runs[0].Status != domain.RunInterrupted {
		t.Fatalf("runs=%+v want single interrupted", runs)
	}
	_ = svc1.CancelRun(ctx, h.RunID)
}
