package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

// scriptedProvider crosses only the app-owned model port: no provider SDK
// type appears in this test's request or event vocabulary.
type scriptedProvider struct{}

func (scriptedProvider) Name() string { return "fake" }

func (scriptedProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	if len(req.Messages) <= 2 {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "calling "})
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "calculator", Input: json.RawMessage(`{"expression":"6*7"}`),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "42"})
	return nil
}

// reasoningProvider streams display-only reasoning before each answer, and one
// tool call in between, so reasoning must survive the tool turn (ticket #146).
type reasoningProvider struct{}

func (reasoningProvider) Name() string { return "fake" }

func (reasoningProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	if len(req.Messages) <= 2 {
		emit(model.StreamEvent{Kind: model.EventReasoningDelta, Text: "need to multiply. "})
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "calling "})
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "calculator", Input: json.RawMessage(`{"expression":"6*7"}`),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventReasoningDelta, Text: "got 42, answer now."})
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "42"})
	return nil
}

func TestEngineCarriesReasoningAcrossToolTurns(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	engine := agent.New(agent.Config{Provider: reasoningProvider{}, Tools: registry, NewID: func() string { return "id" }})
	var reasoning []string
	result, err := engine.Run(context.Background(), agent.Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "fake-model",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
	}, func(sig domain.AgentSignal) {
		if sig.Kind == domain.AgentReasoningDelta {
			reasoning = append(reasoning, sig.Text)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(reasoning, ""); got != "need to multiply. got 42, answer now." {
		t.Fatalf("reasoning signals = %q", got)
	}
	if result.Reasoning != "need to multiply. got 42, answer now." {
		t.Fatalf("result reasoning = %q", result.Reasoning)
	}
	if result.Text != "calling 42" {
		t.Fatalf("reasoning leaked into the answer: %q", result.Text)
	}
}

func TestEngineRunsToolLoopThroughDomainSignals(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	engine := agent.New(agent.Config{Provider: scriptedProvider{}, Tools: registry, NewID: func() string { return "id" }})
	var signals []domain.AgentSignal
	result, err := engine.Run(context.Background(), agent.Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "fake-model",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
	}, func(sig domain.AgentSignal) { signals = append(signals, sig) })
	if err != nil {
		t.Fatal(err)
	}
	if result.Text != "calling 42" {
		t.Fatalf("result text = %q", result.Text)
	}
	seen := map[domain.AgentSignalKind]domain.ToolActivity{}
	for _, sig := range signals {
		seen[sig.Kind] = sig.Tool
	}
	for _, kind := range []domain.AgentSignalKind{
		domain.AgentTextDelta, domain.AgentToolProposed, domain.AgentToolExecuted,
		domain.AgentToolPair,
	} {
		if _, ok := seen[kind]; !ok {
			t.Errorf("missing signal %q", kind)
		}
	}
	if seen[domain.AgentToolProposed].Executed {
		t.Fatal("a proposal must not be marked executed")
	}
	if !seen[domain.AgentToolExecuted].Executed || !strings.Contains(seen[domain.AgentToolExecuted].Output, "42") {
		t.Fatalf("executed activity = %+v", seen[domain.AgentToolExecuted])
	}
	if len(seen[domain.AgentToolPair].AssistantBlocks) != 1 || len(seen[domain.AgentToolPair].ResultBlocks) != 1 {
		t.Fatalf("tool pair = %+v", seen[domain.AgentToolPair])
	}
}

// blockingProvider streams one delta then waits for cancellation, the way a
// real provider read does.
type blockingProvider struct{ started chan struct{} }

func (p *blockingProvider) Name() string { return "blocking" }
func (p *blockingProvider) Stream(ctx context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "partial "})
	close(p.started)
	<-ctx.Done()
	return ctx.Err()
}

// Cancellation reaches a streaming run through the run context alone and
// surfaces as context.Canceled, with deltas already emitted and no tool run.
func TestEngineCancelDuringStream(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	provider := &blockingProvider{started: make(chan struct{})}
	engine := agent.New(agent.Config{Provider: provider, Tools: registry, NewID: func() string { return "id" }})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var sawText bool
	done := make(chan error, 1)
	go func() {
		_, err := engine.Run(ctx, agent.Request{
			ConversationID: "conv-1", RunID: "run-1", ModelRef: "fake-model",
			History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
		}, func(sig domain.AgentSignal) {
			if sig.Kind == domain.AgentTextDelta {
				sawText = true
			}
		})
		done <- err
	}()
	<-provider.started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled run error = %v, want context.Canceled", err)
	}
	if !sawText {
		t.Fatal("text delta streamed before cancel was not emitted")
	}
}

var errProviderBoom = errors.New("provider boom")

type failingProvider struct{}

func (failingProvider) Name() string { return "failing" }
func (failingProvider) Stream(_ context.Context, _ model.StreamRequest, _ func(model.StreamEvent)) error {
	return errProviderBoom
}

// A provider error fails the run with that error and no result text.
func TestEnginePropagatesProviderError(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	engine := agent.New(agent.Config{Provider: failingProvider{}, Tools: registry, NewID: func() string { return "id" }})
	result, err := engine.Run(context.Background(), agent.Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "fake-model",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
	}, func(domain.AgentSignal) {})
	if !errors.Is(err, errProviderBoom) {
		t.Fatalf("run error = %v, want %v", err, errProviderBoom)
	}
	if result.Text != "" {
		t.Fatalf("failed run result text = %q, want empty", result.Text)
	}
}

// alwaysApproveGate models a decision that ended an approval wait: the result
// carries the approval ID, unlike a call that policy or a grant let through.
type alwaysApproveGate struct{}

func (alwaysApproveGate) Authorize(context.Context, agent.ApprovalRequest) (agent.ApprovalResult, error) {
	return agent.ApprovalResult{Allowed: true, ApprovalID: "apr-1"}, nil
}

// Waking from an approval wait is one step owned by the resumed run: the loop
// announces the settled wait before it executes the authorized tool, so the
// status change and its run.started event cannot race the tool loop.
func TestApprovalResumeSignalPrecedesToolExecution(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	engine := agent.New(agent.Config{
		Provider: scriptedProvider{}, Tools: registry, Approvals: alwaysApproveGate{},
		NewID: func() string { return "id" },
	})
	var kinds []domain.AgentSignalKind
	_, err := engine.Run(context.Background(), agent.Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "fake-model",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
	}, func(sig domain.AgentSignal) { kinds = append(kinds, sig.Kind) })
	if err != nil {
		t.Fatal(err)
	}
	resolved, executed := -1, -1
	for i, kind := range kinds {
		switch kind {
		case domain.AgentApprovalResolved:
			if resolved >= 0 {
				t.Fatalf("approval-resolved emitted more than once: %v", kinds)
			}
			resolved = i
		case domain.AgentToolExecuted:
			if executed < 0 {
				executed = i
			}
		}
	}
	if resolved < 0 || executed < 0 || resolved > executed {
		t.Fatalf("approval-resolved (index %d) must precede tool execution (index %d): %v", resolved, executed, kinds)
	}
}
