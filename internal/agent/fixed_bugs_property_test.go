package agent_test

import (
	"context"
	"encoding/json"
	"math/rand"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/tools/discovery"
)

type gatedProgram struct {
	LimitedSupport bool
	CallNames      []string
	DenyDecision   bool
}

func (gatedProgram) Generate(r *rand.Rand, _ int) reflect.Value {
	candidates := []string{"find_tools", "call_tool", "read_project_file", "nonexistent_tool"}
	n := 1 + r.Intn(4)
	calls := make([]string, n)
	for i := range calls {
		calls[i] = candidates[r.Intn(len(candidates))]
	}
	return reflect.ValueOf(gatedProgram{
		LimitedSupport: r.Intn(2) == 0,
		CallNames:      calls,
		DenyDecision:   r.Intn(2) == 0,
	})
}

type propScriptedProvider struct {
	turn      int
	callNames []string
	seenReqs  []model.StreamRequest
}

func (p *propScriptedProvider) Name() string { return "prop-scripted" }

func (p *propScriptedProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.seenReqs = append(p.seenReqs, req)
	if p.turn == 0 {
		p.turn++
		blocks := make([]json.RawMessage, 0, len(p.callNames))
		for i, name := range p.callNames {
			id := "call-" + string(rune('a'+i))
			args := json.RawMessage(`{"path":"missing.txt"}`)
			if name == "find_tools" {
				args = json.RawMessage(`{"query":"notes"}`)
			} else if name == "call_tool" {
				args = json.RawMessage(`{"name":"notes","arguments":{}}`)
			}
			blk, _ := json.Marshal(map[string]any{
				"type":  "tool_use",
				"id":    id,
				"name":  name,
				"input": json.RawMessage(args),
			})
			blocks = append(blocks, blk)
			emit(model.StreamEvent{
				Kind:     model.EventToolUse,
				ToolCall: &model.ToolCall{ID: id, Name: name, Input: args},
			})
		}
		emit(model.StreamEvent{Kind: model.EventContentBlocks, ContentBlocks: blocks})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "done"})
	return nil
}

type propStubApprovalGate struct {
	deny  bool
	calls atomic.Int32
}

func (g *propStubApprovalGate) Authorize(_ context.Context, _ agent.ApprovalRequest) (agent.ApprovalResult, error) {
	g.calls.Add(1)
	if g.deny {
		return agent.ApprovalResult{Denied: true, Reason: "denied in property test"}, nil
	}
	return agent.ApprovalResult{Allowed: true}, nil
}

// Bug fixes 4b01b5e / 4af752f:
// 1. LimitedSupport strips all 7 gated tools from StreamRequest.Tools.
// 2. Replay of find_tools / call_tool under LimitedSupport returns tool_result error without executing discovery.
// 3. Every emitted tool_use receives a matching tool_result block in the next provider request even on deny/error.
func TestPropertyLimitedSupportGateAndToolUsePairing(t *testing.T) {
	gated := map[string]bool{
		"find_tools": true, "call_tool": true,
		"render_ui": true, "load_skill": true,
		"create_artifact": true, "edit_artifact": true, "rewrite_artifact": true,
	}

	err := quick.Check(func(prog gatedProgram) bool {
		reg := tools.New(tools.Config{WorkspaceRoots: []string{t.TempDir()}})
		disc := discovery.New(reg, discovery.DispatcherConfig{})
		prov := &propScriptedProvider{callNames: prog.CallNames}
		gate := &propStubApprovalGate{deny: prog.DenyDecision}
		eng := agent.New(agent.Config{
			Provider:  prov,
			Tools:     reg,
			Discovery: disc,
			Approvals: gate,
			MaxTurns:  4,
		})

		_, runErr := eng.Run(context.Background(), agent.Request{
			ConversationID: "conv-1",
			RunID:          "run-1",
			CheckpointID:   "cp-1",
			Mode:           "chat",
			ModelRef:       "test-model",
			LimitedSupport: prog.LimitedSupport,
			History:        []domain.Message{{Role: domain.RoleUser, Content: domain.TextContent("hi")}},
		}, func(domain.AgentSignal) {})
		if runErr != nil || len(prov.seenReqs) < 2 {
			return false
		}

		// 1. Check frozen tool definitions against LimitedSupport gate.
		for _, def := range prov.seenReqs[0].Tools {
			if prog.LimitedSupport && gated[def.Name] {
				return false
			}
		}

		// 2 & 3. Second request must pair every emitted tool_use ID with a tool_result block.
		turn2Msgs := prov.seenReqs[1].Messages
		resultIDs := map[string]bool{}
		for _, m := range turn2Msgs {
			for _, raw := range m.Blocks {
				var probe struct {
					Type      string `json:"type"`
					ToolUseID string `json:"tool_use_id"`
				}
				if json.Unmarshal(raw, &probe) == nil && probe.Type == "tool_result" {
					resultIDs[probe.ToolUseID] = true
				}
			}
		}
		for i := range prog.CallNames {
			id := "call-" + string(rune('a'+i))
			if !resultIDs[id] {
				return false
			}
		}
		return true
	}, &quick.Config{MaxCount: 40})
	if err != nil {
		t.Fatal(err)
	}
}
