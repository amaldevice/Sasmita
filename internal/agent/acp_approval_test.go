package agent

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// captureGate records the request it authorized and answers from a script.
type captureGate struct {
	mu       sync.Mutex
	last     ApprovalRequest
	verdict  ApprovalResult
	err      error
	onCalled chan struct{}
}

func (g *captureGate) Authorize(ctx context.Context, req ApprovalRequest) (ApprovalResult, error) {
	g.mu.Lock()
	g.last = req
	if g.onCalled != nil {
		close(g.onCalled)
		g.onCalled = nil
	}
	verdict, err := g.verdict, g.err
	g.mu.Unlock()
	if onPending := req.OnPending; onPending != nil {
		approval := &domain.Approval{ID: "apr-test", ToolID: req.ToolID}
		if err := onPending(approval); err != nil {
			return ApprovalResult{}, err
		}
	}
	if err != nil {
		return ApprovalResult{}, err
	}
	// Block gates simulate a user staring at the card: they wait for the run
	// context instead of answering.
	if verdict.Allowed == false && verdict.ApprovalID == "" && verdict.Reason == "block" {
		<-ctx.Done()
		return ApprovalResult{}, ctx.Err()
	}
	return verdict, nil
}

func brokerFixture(gate ApprovalGate) (*acpApprovalBroker, *[]domain.AgentSignal) {
	var signals []domain.AgentSignal
	return &acpApprovalBroker{
		gate:           gate,
		runCtx:         context.Background(),
		runID:          "run-1",
		checkpointID:   "run-1",
		conversationID: "conv-1",
		mode:           "coding",
		projectID:      "p1",
		scopeRoots:     []string{"/tmp"},
		enforceToolset: true,
		saveCheckpoint: func(context.Context) {},
		emit:           func(sig domain.AgentSignal) { signals = append(signals, sig) },
	}, &signals
}

func TestBrokerNormalizesEmptyArguments(t *testing.T) {
	gate := &captureGate{verdict: ApprovalResult{Allowed: true, ApprovalID: "apr-1"}}
	broker, _ := brokerFixture(gate)
	for _, raw := range []json.RawMessage{nil, {}, json.RawMessage("null"), json.RawMessage("  ")} {
		if verdict := broker.RequestApproval(context.Background(), model.ToolApprovalRequest{
			CallID: "c1", ToolID: "acp:shell", Arguments: raw,
		}); !verdict.Allowed {
			t.Fatalf("args %q: verdict = %+v, want allow", string(raw), verdict)
		}
		gate.mu.Lock()
		got := string(gate.last.Arguments)
		gate.mu.Unlock()
		if got != "{}" {
			t.Fatalf("args %q: authorized with %q, want {}", string(raw), got)
		}
	}
}

func TestBrokerForwardsExactArguments(t *testing.T) {
	gate := &captureGate{verdict: ApprovalResult{Allowed: true, ApprovalID: "apr-1"}}
	broker, _ := brokerFixture(gate)
	raw := json.RawMessage(`{"command":"ls"}`)
	if verdict := broker.RequestApproval(context.Background(), model.ToolApprovalRequest{
		CallID: "c1", ToolID: "acp:shell", Arguments: raw,
	}); !verdict.Allowed {
		t.Fatalf("verdict = %+v, want allow", verdict)
	}
	gate.mu.Lock()
	defer gate.mu.Unlock()
	if string(gate.last.Arguments) != string(raw) {
		t.Fatalf("authorized with %q, want exact echo %q", string(gate.last.Arguments), string(raw))
	}
	if gate.last.Source != "acp" || gate.last.PermissionProfile != "acp" || gate.last.Egress != "local" {
		t.Fatalf("metadata = %+v, want source/Egress local and acp profile", gate.last)
	}
	if gate.last.ToolID != "acp:shell" {
		t.Fatalf("toolID = %q, want acp: prefix", gate.last.ToolID)
	}
}

func TestBrokerSharesApprovalSignals(t *testing.T) {
	gate := &captureGate{verdict: ApprovalResult{Allowed: true, ApprovalID: "apr-9"}}
	broker, signals := brokerFixture(gate)
	if verdict := broker.RequestApproval(context.Background(), model.ToolApprovalRequest{
		CallID: "c1", ToolID: "acp:shell", Arguments: json.RawMessage(`{}`),
	}); !verdict.Allowed {
		t.Fatalf("verdict = %+v, want allow", verdict)
	}
	if len(*signals) != 2 || (*signals)[0].Kind != domain.AgentApprovalRequired || (*signals)[1].Kind != domain.AgentApprovalResolved {
		t.Fatalf("signals = %+v, want required then resolved", *signals)
	}
}

func TestBrokerDeniesWithoutGate(t *testing.T) {
	broker, signals := brokerFixture(nil)
	if verdict := broker.RequestApproval(context.Background(), model.ToolApprovalRequest{
		CallID: "c1", ToolID: "acp:shell",
	}); verdict.Allowed {
		t.Fatal("nil gate must deny (fail closed)")
	}
	if len(*signals) != 0 {
		t.Fatalf("denied without a card must emit no signals, got %+v", *signals)
	}
}

func TestBrokerCancelUnblocks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	gate := &captureGate{verdict: ApprovalResult{Reason: "block"}}
	broker, _ := brokerFixture(gate)
	broker.runCtx = ctx
	done := make(chan model.ApprovalVerdict, 1)
	go func() {
		done <- broker.RequestApproval(context.Background(), model.ToolApprovalRequest{CallID: "c1", ToolID: "acp:shell"})
	}()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case verdict := <-done:
		if verdict.Allowed {
			t.Fatal("cancelled approval must deny")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not unblock the broker (readLoop would deadlock)")
	}
}

func TestBrokerDeniesCoordinatorError(t *testing.T) {
	gate := &captureGate{err: errors.New("store unavailable")}
	broker, _ := brokerFixture(gate)
	if verdict := broker.RequestApproval(context.Background(), model.ToolApprovalRequest{CallID: "c1", ToolID: "acp:shell"}); verdict.Allowed {
		t.Fatal("coordinator error must deny")
	}
}
