package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	omniflowacp "github.com/Omniflow-id/Omniflow-ACP/pkg/acp"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	acpwrap "github.com/amaldevice/sasmita/internal/model/adapters/acp"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
	"github.com/amaldevice/sasmita/internal/tools"
)

// handlerCallingStub mirrors acp_stdio's readLoop: it invokes the approval
// handler synchronously with context.Background() while the run context lives
// in the broker closure.
type handlerCallingStub struct {
	handlerNil bool
	decisions  []omniflowacp.ApprovalDecision
}

func (s *handlerCallingStub) Name() string { return "stub-stdio" }

func (s *handlerCallingStub) Capabilities() omniflowacp.Capabilities {
	return omniflowacp.Capabilities{Transport: omniflowacp.TransportACPStdio, SupportsToolApproval: true}
}

func (s *handlerCallingStub) Doctor(ctx context.Context) omniflowacp.HealthStatus {
	return omniflowacp.HealthStatus{Adapter: s.Name(), Available: true}
}

func (s *handlerCallingStub) InitSession(_ context.Context, opts omniflowacp.SessionOptions) (*omniflowacp.Session, error) {
	return &omniflowacp.Session{ID: "sess-stdio", Adapter: s.Name(), WorkDir: opts.WorkDir, Model: opts.Model}, nil
}

func (s *handlerCallingStub) SendPrompt(_ context.Context, sess *omniflowacp.Session, req omniflowacp.Request) (<-chan omniflowacp.Event, error) {
	s.handlerNil = req.ApprovalHandler == nil
	payload := omniflowacp.ToolCallPayload{ID: "call-1", Name: "shell", Arguments: json.RawMessage(`{"command":"ls"}`)}
	if req.ApprovalHandler != nil {
		// stdio invokes the handler with Background; the broker must still
		// answer from the captured run context.
		s.decisions = append(s.decisions, req.ApprovalHandler(context.Background(), payload))
	}
	args, _ := json.Marshal(map[string]string{"command": "ls"})
	ch := make(chan omniflowacp.Event, 4)
	ch <- omniflowacp.Event{Type: omniflowacp.EventToolCall, SessionID: sess.ID, ToolCall: &omniflowacp.ToolCallPayload{ID: "call-1", Name: "shell", Arguments: args}}
	ch <- omniflowacp.Event{Type: omniflowacp.EventToolApprovalRequired, SessionID: sess.ID, ToolCall: &omniflowacp.ToolCallPayload{ID: "call-1", Name: "shell", Arguments: args}}
	ch <- omniflowacp.Event{Type: omniflowacp.EventMessageDelta, SessionID: sess.ID, Text: "listed"}
	ch <- omniflowacp.Event{Type: omniflowacp.EventSessionCompleted, SessionID: sess.ID}
	close(ch)
	return ch, nil
}

func (s *handlerCallingStub) Cancel(_ context.Context, _ string) error { return nil }

func (s *handlerCallingStub) CloseSession(_ context.Context, _ string) error { return nil }

type allowBroker struct{ calls *int }

func (b allowBroker) RequestApproval(context.Context, model.ToolApprovalRequest) model.ApprovalVerdict {
	*b.calls++
	return model.ApprovalAllowOnce()
}

type denyBroker struct{}

func (denyBroker) RequestApproval(context.Context, model.ToolApprovalRequest) model.ApprovalVerdict {
	return model.ApprovalDeny("no")
}

// Seam 1: an allowing broker maps to ApprovalAllowOnce on the wire; the tool
// call surfaces as observed while the approval-required stream event is
// ignored (the synchronous handler owns the decision).
func TestSeam1ACPHandlerAllowMapsToAllowOnce(t *testing.T) {
	ctx := context.Background()
	stub := &handlerCallingStub{}
	var calls int
	a := acpwrap.NewWithInner(stub, "")
	var kinds []model.StreamEventKind
	var observed *model.ToolCall
	err := a.Stream(ctx, model.StreamRequest{
		Messages:       []model.Message{{Role: "user", Content: "list"}},
		ApprovalBroker: allowBroker{calls: &calls},
	}, func(ev model.StreamEvent) {
		kinds = append(kinds, ev.Kind)
		if ev.Kind == model.EventToolObserved {
			observed = ev.ToolCall
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("handler invoked %d times, want 1", calls)
	}
	if len(stub.decisions) != 1 || stub.decisions[0] != omniflowacp.ApprovalAllowOnce {
		t.Fatalf("decisions = %v, want [allow_once]", stub.decisions)
	}
	if observed == nil || observed.Name != "acp:shell" {
		t.Fatalf("observed = %+v, want acp:shell", observed)
	}
	for _, k := range kinds {
		if k == model.EventToolUse {
			t.Fatal("observed ACP tools must not surface as EventToolUse")
		}
	}
}

// Seam 1: a nil broker stays nil on the wire (fail closed); tools are still
// observed on the timeline.
func TestSeam1ACPNilBrokerDeniesFailClosed(t *testing.T) {
	ctx := context.Background()
	stub := &handlerCallingStub{}
	a := acpwrap.NewWithInner(stub, "")
	observed := false
	if err := a.Stream(ctx, model.StreamRequest{
		Messages: []model.Message{{Role: "user", Content: "hi"}},
	}, func(ev model.StreamEvent) {
		if ev.Kind == model.EventToolObserved {
			observed = true
		}
	}); err != nil {
		t.Fatal(err)
	}
	if !stub.handlerNil {
		t.Fatal("nil broker must leave ApprovalHandler nil so the transport denies")
	}
	if !observed {
		t.Fatal("tool steps must still be observed when approval is denied-by-default")
	}
}

// Seam 1: cancelling the run context unblocks a handler invoked with
// Background (stdio semantics) and settles the stream as cancelled.
func TestSeam1ACPHandlerCancelUnblocks(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stub := &handlerCallingStub{}
	block := blockBroker{entered: make(chan struct{})}
	a := acpwrap.NewWithInner(stub, "")
	done := make(chan error, 1)
	go func() {
		done <- a.Stream(ctx, model.StreamRequest{
			Messages:       []model.Message{{Role: "user", Content: "hi"}},
			ApprovalBroker: block,
		}, func(model.StreamEvent) {})
	}()
	<-block.entered
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("err = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancel did not unblock the approval handler (readLoop would deadlock)")
	}
	if len(stub.decisions) != 1 || stub.decisions[0] != omniflowacp.ApprovalDeny {
		t.Fatalf("decisions = %v, want [deny] after cancel", stub.decisions)
	}
}

// blockBroker waits on the passed context, proving the adapter forwarded the
// run context instead of the handler's Background.
type blockBroker struct{ entered chan struct{} }

func (b blockBroker) RequestApproval(ctx context.Context, _ model.ToolApprovalRequest) model.ApprovalVerdict {
	close(b.entered)
	<-ctx.Done()
	return model.ApprovalDeny("cancelled")
}

// Seam 1: policy routes source == "acp" before the Mode tool set, so custom
// user Modes do not blanket-deny external tools. Only the acp profile passes,
// always as Approval, and project grants never auto-allow.
func TestSeam1ACPPolicyRoutesBeforeToolset(t *testing.T) {
	engine := policy.New()
	acpReq := policy.Request{
		ToolID: "acp:shell", Arguments: json.RawMessage(`{"command":"ls"}`),
		Mode: policy.ModeCoding, Source: "acp", Egress: "local", PermissionProfile: "acp",
		AllowedToolIDs: []string{}, EnforceToolset: true,
	}
	if got := engine.Evaluate(acpReq, false); got.Outcome != policy.Approval {
		t.Fatalf("acp with empty toolset = %q, want approval", got.Outcome)
	}
	if got := engine.Evaluate(acpReq, true); got.Outcome != policy.Approval {
		t.Fatalf("acp with grant = %q, want approval (grants ignored)", got.Outcome)
	}
	acpReq.PermissionProfile = "read_only"
	if got := engine.Evaluate(acpReq, false); got.Outcome != policy.Deny {
		t.Fatalf("acp with wrong profile = %q, want deny", got.Outcome)
	}
	acpReq.PermissionProfile = ""
	if got := engine.Evaluate(acpReq, false); got.Outcome != policy.Deny {
		t.Fatalf("acp with empty profile = %q, want deny", got.Outcome)
	}
	// The toolset gate still guards built-ins.
	builtIn := policy.Request{
		ToolID: "calculator", Mode: policy.ModeCoding,
		AllowedToolIDs: []string{}, EnforceToolset: true,
	}
	if got := engine.Evaluate(builtIn, false); got.Outcome != policy.Deny {
		t.Fatalf("built-in outside toolset = %q, want deny", got.Outcome)
	}
}

// observedProvider emits one external tool step plus an answer. The missing
// broker fails the stream, proving the loop always wires one.
type observedProvider struct{ brokerSeen *bool }

func (p observedProvider) Name() string { return "acp:observed" }

func (p observedProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	if req.ApprovalBroker == nil {
		return errors.New("approval broker missing")
	}
	if p.brokerSeen != nil {
		*p.brokerSeen = true
	}
	emit(model.StreamEvent{Kind: model.EventToolObserved, ToolCall: &model.ToolCall{
		ID: "t1", Name: "acp:shell", Input: json.RawMessage(`{"command":"ls"}`),
	}})
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "done"})
	return nil
}

// Seam 1: observed ACP steps surface as executed timeline signals without
// entering calls or invoking the built-in tool registry: no proposal and no
// tool pair is emitted.
func TestSeam1ACPObservedSurfacesWithoutDispatch(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	var brokerSeen bool
	engine := agent.New(agent.Config{Provider: observedProvider{brokerSeen: &brokerSeen}, Tools: registry, NewID: newIDGenerator()})
	var signals []domain.AgentSignal
	result, err := engine.Run(context.Background(), agent.Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "mock-fast",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("list")}},
	}, func(sig domain.AgentSignal) { signals = append(signals, sig) })
	if err != nil {
		t.Fatal(err)
	}
	if !brokerSeen {
		t.Fatal("loop must wire an approval broker into every ACP request")
	}
	if result.Text != "done" {
		t.Fatalf("result text = %q, want done", result.Text)
	}
	var executed *domain.ToolActivity
	for _, sig := range signals {
		switch sig.Kind {
		case domain.AgentToolProposed:
			t.Fatal("observed tools must not be proposed to the built-in registry")
		case domain.AgentToolPair:
			t.Fatal("observed tools must not produce a tool pair")
		case domain.AgentToolExecuted:
			activity := sig.Tool
			executed = &activity
		}
	}
	if executed == nil {
		t.Fatal("missing tool_executed signal for the observed step")
	}
	if !executed.Executed || executed.Egress != "local" || executed.Name != "acp:shell" {
		t.Fatalf("executed activity = %+v, want Executed/Egress local/acp:shell", *executed)
	}
	if string(executed.Input) != `{"command":"ls"}` {
		t.Fatalf("input = %s, want exact echo", string(executed.Input))
	}
}

// acpBindingStore is a minimal ApprovalStore double for the binding proof:
// the first lookup misses (a fresh card), then the card persists.
type acpBindingStore struct {
	approval *domain.Approval
}

func (s *acpBindingStore) CreateApproval(_ context.Context, a *domain.Approval) error {
	copy := *a
	s.approval = &copy
	return nil
}

func (s *acpBindingStore) GetApproval(_ context.Context, _ string) (*domain.Approval, error) {
	if s.approval == nil {
		return nil, domain.ErrApprovalNotFound
	}
	copy := *s.approval
	return &copy, nil
}

func (s *acpBindingStore) FindApproval(_ context.Context, _, _, _, _ string) (*domain.Approval, error) {
	if s.approval == nil {
		return nil, domain.ErrApprovalNotFound
	}
	copy := *s.approval
	return &copy, nil
}

func (s *acpBindingStore) ResolveApproval(_ context.Context, _, status, decision string, at time.Time) error {
	s.approval.Status = status
	s.approval.Decision = decision
	s.approval.ResolvedAt = &at
	return nil
}

func (s *acpBindingStore) SupersedeApproval(_ context.Context, _ string) error {
	s.approval.Status = domain.ApprovalSuperseded
	return nil
}

func (s *acpBindingStore) AddGrant(_ context.Context, _ *domain.PolicyGrant) error { return nil }

func (s *acpBindingStore) HasGrant(_ context.Context, _, _, _, _ string) (bool, error) {
	return false, nil
}

// Seam 1 (verify-approval-binding): an ACP approval binds the exact arguments
// and the policy snapshot. A changed echo or a rotated policy fails closed,
// and answering on the exact card succeeds exactly once.
func TestSeam1ACPApprovalBinding(t *testing.T) {
	ctx := context.Background()
	store := &acpBindingStore{}
	coordinator := runtime.NewApprovalCoordinator(store, policy.New())
	args := json.RawMessage(`{"command":"ls"}`)
	req := runtime.ApprovalRequest{
		RunID: "run-1", CheckpointID: "run-1", ConversationID: "c1",
		CallID: "call-1", ToolID: "acp:shell", Mode: "coding", ProjectID: "p1",
		Arguments: args, Source: "acp", Egress: "local", PermissionProfile: "acp",
	}
	decided := make(chan runtime.ApprovalResult, 1)
	go func() {
		verdict, err := coordinator.Authorize(ctx, req)
		if err != nil {
			t.Error(err)
			return
		}
		decided <- verdict
	}()
	// Wait for the card to exist, then prove stale echoes fail closed.
	deadline := time.Now().Add(5 * time.Second)
	for store.approval == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if store.approval == nil {
		t.Fatal("no approval card was created")
	}
	if err := coordinator.Resolve(ctx, store.approval.ID, "allow_once", json.RawMessage(`{"command":"rm -rf /"}`)); !errors.Is(err, domain.ErrApprovalStale) {
		t.Fatalf("changed args resolve err = %v, want ErrApprovalStale", err)
	}
	if err := coordinator.Resolve(ctx, store.approval.ID, "allow_once", nil); !errors.Is(err, domain.ErrApprovalStale) {
		t.Fatalf("empty echo resolve err = %v, want ErrApprovalStale", err)
	}
	if err := coordinator.Resolve(ctx, store.approval.ID, "allow_once", args); err != nil {
		t.Fatalf("exact echo resolve err = %v", err)
	}
	select {
	case verdict := <-decided:
		if !verdict.Allowed || verdict.ApprovalID == "" {
			t.Fatalf("verdict = %+v, want allowed with approval ID", verdict)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Authorize did not settle after the exact resolve")
	}
	if !strings.HasPrefix(store.approval.ToolID, "acp:") {
		t.Fatalf("stored tool = %q, want acp: prefix", store.approval.ToolID)
	}
}
