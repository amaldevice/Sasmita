package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
)

// Decoded views of the persisted checkpoint blob (ticket #228): tests assert
// the stored contract, not the private Go types that produced it.
type storedCall228 struct {
	CallID      string          `json:"callId"`
	Status      string          `json:"status"`
	ResultBlock json.RawMessage `json:"resultBlock,omitempty"`
}
type storedTurn228 struct {
	AssistantBlocks []json.RawMessage `json:"assistantBlocks"`
	Calls           []storedCall228   `json:"calls"`
	Usage           *model.Usage      `json:"usage,omitempty"`
}
type storedCheckpoint228 struct {
	Version   int                    `json:"version"`
	TurnsUsed int                    `json:"turnsUsed"`
	Turn      *storedTurn228         `json:"turn,omitempty"`
	Revisions map[string]interface{} `json:"revisions,omitempty"`
	Working   []domain.Message       `json:"working,omitempty"`
}

func decodeStored228(t *testing.T, states memoryStore, runID string) storedCheckpoint228 {
	t.Helper()
	raw, ok := states[checkpointKey(runID)]
	if !ok {
		t.Fatalf("no checkpoint stored for %s", runID)
	}
	var ckpt storedCheckpoint228
	if err := json.Unmarshal(raw, &ckpt); err != nil {
		t.Fatalf("stored checkpoint is not JSON: %v (%s)", err, raw)
	}
	return ckpt
}

type twoCallProvider228 struct{ calls int }

func (*twoCallProvider228) Name() string { return "two-call" }
func (p *twoCallProvider228) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	if p.calls > 1 {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "done"})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventUsage, Usage: &model.Usage{ProviderID: "p", ModelID: "m", OutputTokens: 10}})
	emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{ID: "c1", Name: "probe", Input: json.RawMessage(`{"n":1}`)}})
	emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{ID: "c2", Name: "probe", Input: json.RawMessage(`{"n":2}`)}})
	return nil
}

type allowFirstCrashSecondGate228 struct{ calls int }

func (g *allowFirstCrashSecondGate228) Authorize(context.Context, ApprovalRequest) (ApprovalResult, error) {
	g.calls++
	if g.calls >= 2 {
		return ApprovalResult{}, context.Canceled
	}
	return ApprovalResult{Allowed: true}, nil
}

type echoTool228 struct{}

func (echoTool228) Spec() tools.Spec {
	return tools.Spec{Name: "probe", Description: "echo", InputSchema: json.RawMessage(`{"type":"object"}`)}
}
func (echoTool228) Execute(_ context.Context, in json.RawMessage) (string, error) {
	return "ok:" + string(in), nil
}

// probeTool228 records the checkpoint visible while it executes.
type probeTool228 struct {
	states memoryStore
	seen   []string
}

func (p *probeTool228) Spec() tools.Spec {
	return tools.Spec{Name: "probe", Description: "probe", InputSchema: json.RawMessage(`{"type":"object"}`)}
}
func (p *probeTool228) Execute(_ context.Context, _ json.RawMessage) (string, error) {
	raw := p.states[checkpointKey("run-1")]
	var ckpt storedCheckpoint228
	if err := json.Unmarshal(raw, &ckpt); err == nil && ckpt.Turn != nil {
		for _, c := range ckpt.Turn.Calls {
			p.seen = append(p.seen, c.CallID+"="+c.Status)
		}
	}
	return "ok", nil
}

// Crash after the first of two calls: the retained checkpoint holds only the
// in-flight turn, first call done with its result, second pending, plus the
// per-turn usage and turnsUsed.
func TestCheckpointV2RetainsInFlightTurnAfterCrash(t *testing.T) {
	states := memoryStore{}
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	registry.Register(echoTool228{})
	eng := New(Config{
		Provider: &twoCallProvider228{}, Tools: registry, States: states,
		Approvals: &allowFirstCrashSecondGate228{}, NewID: func() string { return "id" },
	})
	_, err := eng.Run(context.Background(), Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("go")}},
	}, func(domain.AgentSignal) {})
	if err != context.Canceled {
		t.Fatalf("run error = %v, want context.Canceled", err)
	}
	ckpt := decodeStored228(t, states, "run-1")
	if ckpt.Version != 2 {
		t.Fatalf("checkpoint version = %d, want 2", ckpt.Version)
	}
	if len(ckpt.Working) != 0 {
		t.Fatalf("checkpoint must hold only the in-flight turn, got %d working messages", len(ckpt.Working))
	}
	if ckpt.TurnsUsed != 1 {
		t.Fatalf("turnsUsed = %d, want 1", ckpt.TurnsUsed)
	}
	if ckpt.Turn == nil {
		t.Fatal("checkpoint turn = nil, want retained in-flight turn")
	}
	if len(ckpt.Turn.AssistantBlocks) != 2 {
		t.Fatalf("assistant blocks = %d, want 2 complete blocks", len(ckpt.Turn.AssistantBlocks))
	}
	if len(ckpt.Turn.Calls) != 2 || ckpt.Turn.Calls[0].CallID != "c1" || ckpt.Turn.Calls[0].Status != "done" ||
		len(ckpt.Turn.Calls[0].ResultBlock) == 0 {
		t.Fatalf("first call = %+v, want done with stored result block", ckpt.Turn.Calls)
	}
	if ckpt.Turn.Calls[1].CallID != "c2" || ckpt.Turn.Calls[1].Status != "pending" {
		t.Fatalf("second call = %+v, want pending", ckpt.Turn.Calls[1])
	}
	if ckpt.Turn.Usage == nil || ckpt.Turn.Usage.OutputTokens != 10 {
		t.Fatalf("turn usage = %+v, want 10 output tokens for this turn only", ckpt.Turn.Usage)
	}
}

// While a tool executes, the checkpoint must say "executing" for that call.
func TestCheckpointMarksCallExecutingDuringExecution(t *testing.T) {
	states := memoryStore{}
	probe := &probeTool228{states: states}
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	registry.Register(probe)
	eng := New(Config{
		Provider: &twoCallProvider228{}, Tools: registry, States: states,
		NewID: func() string { return "id" },
	})
	if _, err := eng.Run(context.Background(), Request{
		ConversationID: "conv-1", RunID: "run-1", CheckpointID: "run-1", ModelRef: "fake",
		History: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("go")}},
	}, func(domain.AgentSignal) {}); err != nil {
		t.Fatal(err)
	}
	want := []string{"c1=executing", "c2=pending", "c1=done", "c2=executing"}
	if len(probe.seen) != len(want) {
		t.Fatalf("execution snapshots = %v, want %v", probe.seen, want)
	}
	for i := range want {
		if probe.seen[i] != want[i] {
			t.Fatalf("execution snapshots = %v, want %v", probe.seen, want)
		}
	}
	// After completion the turn commits and the checkpoint no longer holds it.
	ckpt := decodeStored228(t, states, "run-1")
	if ckpt.Turn != nil {
		t.Fatalf("checkpoint turn after completion = %+v, want cleared", ckpt.Turn)
	}
}

// A legacy (unversioned) or unsupported checkpoint is treated as absent:
// no working history and no revision budget leak out of it.
func TestLegacyCheckpointTreatedAsAbsent228(t *testing.T) {
	for name, blob := range map[string]string{
		"legacy":  `{"working":[{"id":"u1","role":"user","content":[{"type":"text","text":"hi"}]}],"revisions":{"art1":{"attempts":2}}}`,
		"future":  `{"version":99,"turnsUsed":3,"revisions":{"art1":{"attempts":2}}}`,
		"garbage": `not json`,
	} {
		t.Run(name, func(t *testing.T) {
			states := memoryStore{checkpointKey("run-1"): []byte(blob)}
			eng := &engine{cfg: Config{States: states}}
			resumed := &loopAgent{
				engine: eng, req: Request{RunID: "run-1", CheckpointID: "run-1"},
				working: []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("fresh")}},
			}
			resumed.restoreCheckpoint(context.Background())
			if len(resumed.revisions) != 0 {
				t.Fatalf("revisions leaked from %s checkpoint: %v", name, resumed.revisions)
			}
			if len(resumed.working) != 1 || resumed.working[0].ID != "u1" {
				t.Fatalf("working = %+v, want untouched fresh history", resumed.working)
			}
			if resumed.turnsUsed != 0 {
				t.Fatalf("turnsUsed = %d, want 0 for absent checkpoint", resumed.turnsUsed)
			}
		})
	}
}
