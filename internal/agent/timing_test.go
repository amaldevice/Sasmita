package agent_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

const (
	ttftSleep      = 40 * time.Millisecond
	streamSleep    = 40 * time.Millisecond
	approvalSleep  = 500 * time.Millisecond
	toolSleep      = 500 * time.Millisecond
	generationWant = 2 * (ttftSleep + streamSleep) // two provider turns
)

// slowTool blocks inside Execute so the test can prove tool time never enters
// the generation span.
type slowTool struct{}

func (slowTool) Spec() tools.Spec {
	return tools.Spec{Name: "slow", Description: "waits", InputSchema: json.RawMessage(`{"type":"object"}`)}
}

func (slowTool) Execute(context.Context, json.RawMessage) (string, error) {
	time.Sleep(toolSleep)
	return "done", nil
}

// slowGate models a human leaving the Approval card on screen.
type slowGate struct{}

func (slowGate) Authorize(context.Context, agent.ApprovalRequest) (agent.ApprovalResult, error) {
	time.Sleep(approvalSleep)
	return agent.ApprovalResult{Allowed: true}, nil
}

// timedProvider streams two turns: a tool call, then the final answer. It
// sleeps before the first delta of each turn and again while streaming.
type timedProvider struct{ calls int }

func (*timedProvider) Name() string { return "timed" }

func (p *timedProvider) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	time.Sleep(ttftSleep)
	if p.calls == 1 {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "calling "})
		time.Sleep(streamSleep)
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "slow", Input: json.RawMessage(`{}`),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "42"})
	time.Sleep(streamSleep)
	emit(model.StreamEvent{Kind: model.EventUsage, Usage: &model.Usage{
		ProviderID: "timed", ModelID: "timed-model", OutputTokens: 10,
	}})
	return nil
}

// An Approval wait and a local tool execution sit between provider turns. They
// belong to the run's wall clock, never to TTFT or the generation span.
func TestTimingExcludesApprovalWaitAndToolExecution(t *testing.T) {
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	registry.Register(slowTool{})
	engine := agent.New(agent.Config{
		Provider: &timedProvider{}, Tools: registry, Approvals: slowGate{},
		NewID: func() string { return "id" },
	})

	started := time.Now()
	result, err := engine.Run(context.Background(), agent.Request{
		ConversationID: "conv-1", RunID: "run-1", ModelRef: "timed-model",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
	}, func(domain.AgentSignal) {})
	elapsed := time.Since(started)
	if err != nil {
		t.Fatal(err)
	}

	if elapsed < approvalSleep+toolSleep {
		t.Fatalf("run elapsed = %v, want at least the approval and tool waits", elapsed)
	}
	// One provider TTFT, far below the approval wait that follows it.
	if result.TTFTMS < int64(ttftSleep.Milliseconds()) || result.TTFTMS >= int64(approvalSleep.Milliseconds()) {
		t.Fatalf("ttft = %d ms, want roughly one provider TTFT (%v)", result.TTFTMS, ttftSleep)
	}
	// Both provider spans, far below the approval and tool waits between them.
	if result.GenerationMS < int64(generationWant.Milliseconds()) ||
		result.GenerationMS >= int64((approvalSleep+toolSleep).Milliseconds()) {
		t.Fatalf("generation = %d ms, want roughly the two provider spans (%v)", result.GenerationMS, generationWant)
	}
	if result.Usage == nil || result.Usage.OutputTokens != 10 {
		t.Fatalf("usage = %+v, want 10 output tokens", result.Usage)
	}
}
