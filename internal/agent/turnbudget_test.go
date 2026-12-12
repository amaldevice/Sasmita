package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

// budgetProvider231 scripts model turns: "tools-then-text" proposes a tool on
// turns 1-2 and answers on the extra request; "always-tools" never answers;
// "final-text" answers on the final turn itself.
type budgetProvider231 struct {
	mode     string
	calls    int
	requests []model.StreamRequest
}

func (*budgetProvider231) Name() string { return "budget-fake" }

func (p *budgetProvider231) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	p.requests = append(p.requests, req)
	toolTurn := func() error {
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: fmt.Sprintf("call-%d", p.calls), Name: "probe231", Input: json.RawMessage(`{"n":1}`),
		}})
		return nil
	}
	switch p.mode {
	case "intermediate-text-extra-empty":
		// Turn 1: intermediate text + tool. Final turn: tool only (suppressed).
		// Extra request: no text at all. Must FAIL (finding 10): completion
		// after the budget-exhausted extra request requires text BY that
		// extra request, not cumulative intermediate text.
		if p.calls == 1 {
			emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "working on it "})
		}
		return toolTurn()
	case "always-tools":
		return toolTurn()
	case "final-text":
		if p.calls == 1 {
			return toolTurn()
		}
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "wrap up"})
		return nil
	default: // tools-then-text
		if p.calls >= 3 {
			emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "final answer"})
			return nil
		}
		return toolTurn()
	}
}

type countingTool231 struct{ execs int }

func (*countingTool231) Spec() tools.Spec {
	return tools.Spec{Name: "probe231", Description: "probe", InputSchema: json.RawMessage(`{"type":"object"}`)}
}
func (c *countingTool231) Execute(_ context.Context, in json.RawMessage) (string, error) {
	c.execs++
	return "ok:" + string(in), nil
}

func requestText231(req model.StreamRequest) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(m.Role)
		b.WriteString(m.Content)
		for _, block := range m.Blocks {
			b.Write(block)
		}
	}
	return b.String()
}

func runBudget231(t *testing.T, p *budgetProvider231) (Result, []domain.AgentSignal, *countingTool231, error) {
	t.Helper()
	tool := &countingTool231{}
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	registry.Register(tool)
	id := 0
	eng := New(Config{
		Provider: p, Tools: registry, States: memoryStore{}, MaxTurns: 2,
		NewID: func() string { id++; return fmt.Sprintf("id-%d", id) },
	})
	var signals []domain.AgentSignal
	result, err := eng.Run(context.Background(), Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
		MaxTurns: 2,
		History:  []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("go")}},
	}, func(sig domain.AgentSignal) { signals = append(signals, sig) })
	return result, signals, tool, err
}

func countKind231(signals []domain.AgentSignal, kind domain.AgentSignalKind) int {
	n := 0
	for _, s := range signals {
		if s.Kind == kind {
			n++
		}
	}
	return n
}

// Final-turn tool calls are not executed: the model gets a budget-exhausted
// tool result and ONE extra request, which answers.
func TestTurnBudgetSuppressesFinalToolsAndAnswers231(t *testing.T) {
	p := &budgetProvider231{mode: "tools-then-text"}
	result, signals, tool, err := runBudget231(t, p)
	if err != nil {
		t.Fatalf("run error = %v, want completion with the extra-request answer", err)
	}
	if !strings.Contains(result.Text, "final answer") {
		t.Fatalf("result text = %q, want the extra-request answer", result.Text)
	}
	if tool.execs != 1 {
		t.Fatalf("tool executions = %d, want 1 (final-turn call suppressed)", tool.execs)
	}
	if p.calls != 3 {
		t.Fatalf("provider calls = %d, want 3 (2 turns + 1 extra)", p.calls)
	}
	if n := countKind231(signals, domain.AgentTurnBudgetReached); n != 1 {
		t.Fatalf("turn_budget_reached signals = %d, want 1", n)
	}
	// Append-only note: exactly one canonical user context_note, present in
	// the final turn's request and before the budget-exhausted result.
	notes := 0
	for _, s := range signals {
		if s.Kind == domain.AgentContextNote && s.Message != nil {
			notes++
			if s.Message.Role != domain.RoleUser || len(s.Message.Content) != 1 || s.Message.Content[0].Type != "context_note" {
				t.Fatalf("note message = %+v, want one user context_note part", s.Message)
			}
			if !strings.Contains(strings.ToLower(s.Message.Content[0].Text), "budget") {
				t.Fatalf("note text = %q, want it to name the turn budget", s.Message.Content[0].Text)
			}
		}
	}
	if notes != 1 {
		t.Fatalf("context note signals = %d, want 1", notes)
	}
	if len(p.requests) != 3 || !strings.Contains(requestText231(p.requests[1]), "context_note") &&
		!strings.Contains(strings.ToLower(requestText231(p.requests[1])), "budget") {
		t.Fatalf("final-turn request missing the budget note: %v", p.requests)
	}
	if !strings.Contains(strings.ToLower(requestText231(p.requests[2])), "budget") {
		t.Fatalf("extra request missing the budget-exhausted result: %s", requestText231(p.requests[2]))
	}
	// The suppressed turn still commits assistant+budget results as a pair.
	pairs := 0
	for _, s := range signals {
		if s.Kind == domain.AgentToolPair {
			pairs++
			joined := string(s.Tool.ResultBlocks[0])
			if pairs == 2 && !strings.Contains(strings.ToLower(joined), "budget") {
				t.Fatalf("suppressed pair result = %s, want a budget-exhausted result", joined)
			}
		}
	}
	if pairs != 2 {
		t.Fatalf("tool pair signals = %d, want 2 (executed turn + suppressed final turn)", pairs)
	}
}

// A model that answers on the final turn completes without the extra request.
func TestTurnBudgetFinalAnswerNeedsNoExtraRequest231(t *testing.T) {
	p := &budgetProvider231{mode: "final-text"}
	result, signals, tool, err := runBudget231(t, p)
	if err != nil {
		t.Fatalf("run error = %v", err)
	}
	if !strings.Contains(result.Text, "wrap up") {
		t.Fatalf("result text = %q", result.Text)
	}
	if p.calls != 2 || tool.execs != 1 {
		t.Fatalf("provider calls = %d, execs = %d; want 2 and 1", p.calls, tool.execs)
	}
	if n := countKind231(signals, domain.AgentTurnBudgetReached); n != 1 {
		t.Fatalf("turn_budget_reached signals = %d, want 1", n)
	}
}

// The run fails only when no answer text exists after the extra request.
func TestTurnBudgetFailsOnlyWhenNoAnswerText231(t *testing.T) {
	p := &budgetProvider231{mode: "always-tools"}
	_, signals, tool, err := runBudget231(t, p)
	if err == nil {
		t.Fatal("run error = nil, want failure when the extra request yields no text")
	}
	if tool.execs != 1 {
		t.Fatalf("tool executions = %d, want 1 (final and extra calls suppressed)", tool.execs)
	}
	if p.calls != 3 {
		t.Fatalf("provider calls = %d, want 3 (2 turns + exactly 1 extra)", p.calls)
	}
	if n := countKind231(signals, domain.AgentTurnBudgetReached); n != 1 {
		t.Fatalf("turn_budget_reached signals = %d, want 1", n)
	}
}
