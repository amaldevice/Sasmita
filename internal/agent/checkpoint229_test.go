package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

// countingTool229 records every execution so resume tests can prove
// at-most-once execution across process restarts.
type countingTool229 struct{ inputs []string }

func (c *countingTool229) Spec() tools.Spec {
	return tools.Spec{Name: "probe", Description: "counting probe", InputSchema: json.RawMessage(`{"type":"object"}`)}
}
func (c *countingTool229) Execute(_ context.Context, in json.RawMessage) (string, error) {
	c.inputs = append(c.inputs, string(in))
	return "ok:" + string(in), nil
}

type allowGate229 struct{}

func (allowGate229) Authorize(context.Context, ApprovalRequest) (ApprovalResult, error) {
	return ApprovalResult{Allowed: true}, nil
}

type crashGate229 struct{}

func (crashGate229) Authorize(context.Context, ApprovalRequest) (ApprovalResult, error) {
	return ApprovalResult{}, context.Canceled
}

// textProvider229 only ever answers with plain text; streams counts calls.
type textProvider229 struct{ streams int }

func (p *textProvider229) Name() string { return "text-229" }
func (p *textProvider229) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.streams++
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "final answer"})
	return nil
}

func probeRegistry229(t *testing.T, tool *countingTool229) *tools.Registry {
	t.Helper()
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	registry.Register(tool)
	return registry
}

func resultContent229(t *testing.T, block json.RawMessage) string {
	t.Helper()
	var decoded struct {
		Content string `json:"content"`
	}
	if err := json.Unmarshal(block, &decoded); err != nil {
		t.Fatalf("result block is not JSON: %v (%s)", err, block)
	}
	return decoded.Content
}

func toolPair229(t *testing.T, signals []domain.AgentSignal) domain.ToolActivity {
	t.Helper()
	for _, sig := range signals {
		if sig.Kind == domain.AgentToolPair {
			return sig.Tool
		}
	}
	t.Fatalf("no AgentToolPair signal in %v", signals)
	return domain.ToolActivity{}
}

// Double resume (#229): a turn with one done call and one pending call is
// interrupted again during the first resume, then completed by a second
// resume. The done call must never re-execute, the model must not be called
// for the in-flight turn, and the pending call executes exactly once.
func TestResumeInFlightTurnTwiceSkipsDoneAndExecutesPendingOnce(t *testing.T) {
	ctx := context.Background()
	states := memoryStore{}
	tool := &countingTool229{}
	history := []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("go")}}
	req := Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
		History: history,
	}

	// Process 1: c1 runs to done, the process dies authorizing c2.
	first := New(Config{
		Provider: &twoCallProvider228{}, Tools: probeRegistry229(t, tool), States: states,
		Approvals: &allowFirstCrashSecondGate228{}, NewID: func() string { return "id" },
	})
	if _, err := first.Run(ctx, req, func(domain.AgentSignal) {}); err != context.Canceled {
		t.Fatalf("first run error = %v, want context.Canceled", err)
	}
	if len(tool.inputs) != 1 {
		t.Fatalf("executions after first crash = %v, want exactly c1", tool.inputs)
	}

	// Process 2 (first resume): dies again authorizing the pending call.
	// The model must not be streamed for the in-flight turn and nothing new
	// may execute.
	provider2 := &textProvider229{}
	second := New(Config{
		Provider: provider2, Tools: probeRegistry229(t, tool), States: states,
		Approvals: crashGate229{}, NewID: func() string { return "id" },
	})
	if _, err := second.Run(ctx, req, func(domain.AgentSignal) {}); err != context.Canceled {
		t.Fatalf("first resume error = %v, want context.Canceled", err)
	}
	if provider2.streams != 0 {
		t.Fatalf("first resume streamed the model %d times for the in-flight turn, want 0", provider2.streams)
	}
	if len(tool.inputs) != 1 {
		t.Fatalf("executions after first resume crash = %v, want still only c1", tool.inputs)
	}

	// Process 3 (second resume): c2 executes once, then the model answers.
	provider3 := &textProvider229{}
	third := New(Config{
		Provider: provider3, Tools: probeRegistry229(t, tool), States: states,
		Approvals: allowGate229{}, NewID: func() string { return "id" },
	})
	var signals []domain.AgentSignal
	result, err := third.Run(ctx, req, func(sig domain.AgentSignal) { signals = append(signals, sig) })
	if err != nil {
		t.Fatalf("second resume: %v", err)
	}
	if result.Text != "final answer" {
		t.Fatalf("second resume text = %q, want final answer", result.Text)
	}
	if provider3.streams != 1 {
		t.Fatalf("second resume streamed the model %d times, want 1 (only the post-turn answer)", provider3.streams)
	}
	if len(tool.inputs) != 2 || tool.inputs[0] != `{"n":1}` || tool.inputs[1] != `{"n":2}` {
		t.Fatalf("tool executions = %v, want exactly c1 then c2 once each", tool.inputs)
	}
	pair := toolPair229(t, signals)
	if len(pair.AssistantBlocks) != 2 || len(pair.ResultBlocks) != 2 {
		t.Fatalf("committed turn blocks = %d assistant / %d results, want 2/2", len(pair.AssistantBlocks), len(pair.ResultBlocks))
	}
	if got := resultContent229(t, pair.ResultBlocks[0]); got != `ok:{"n":1}` {
		t.Fatalf("done call result content = %q, want the stored result reused verbatim", got)
	}
	if got := resultContent229(t, pair.ResultBlocks[1]); got != `ok:{"n":2}` {
		t.Fatalf("pending call result content = %q, want its fresh execution result", got)
	}
}

// A call interrupted mid-execution is never silently retried (#229): it
// becomes an explicit unknown-result failure with a tool.failed event, while
// a later pending call still runs through the normal path.
func TestResumeExecutingCallYieldsUnknownResult(t *testing.T) {
	ctx := context.Background()
	tool := &countingTool229{}
	blob := `{"version":2,"turnsUsed":1,"turn":{"assistantBlocks":[` +
		`{"type":"tool_use","id":"c9","name":"probe","input":{"n":9}},` +
		`{"type":"tool_use","id":"c10","name":"probe","input":{"n":10}}],` +
		`"calls":[` +
		`{"callId":"c9","name":"probe","input":{"n":9},"status":"executing"},` +
		`{"callId":"c10","name":"probe","input":{"n":10},"status":"pending"}]}}`
	states := memoryStore{checkpointKey("run-1"): []byte(blob)}
	provider := &textProvider229{}
	eng := New(Config{
		Provider: provider, Tools: probeRegistry229(t, tool), States: states,
		Approvals: allowGate229{}, NewID: func() string { return "id" },
	})
	var signals []domain.AgentSignal
	if _, err := eng.Run(ctx, Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("go")}},
	}, func(sig domain.AgentSignal) { signals = append(signals, sig) }); err != nil {
		t.Fatalf("resume: %v", err)
	}
	if len(tool.inputs) != 1 || tool.inputs[0] != `{"n":10}` {
		t.Fatalf("tool executions = %v, want only the pending c10 (never retry executing c9)", tool.inputs)
	}
	failed := 0
	for _, sig := range signals {
		if sig.Kind == domain.AgentToolFailed && sig.Tool.CallID == "c9" && strings.Contains(sig.Tool.Error, "outcome unknown") {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("tool.failed unknown-result events for c9 = %d, want exactly 1: %+v", failed, signals)
	}
	pair := toolPair229(t, signals)
	if len(pair.ResultBlocks) != 2 || !strings.Contains(resultContent229(t, pair.ResultBlocks[0]), "outcome unknown") {
		t.Fatalf("committed results = %s, want explicit unknown-result block for c9", pair.ResultBlocks)
	}
	if got := resultContent229(t, pair.ResultBlocks[1]); got != `ok:{"n":10}` {
		t.Fatalf("pending call result content = %q, want executed result", got)
	}
}
