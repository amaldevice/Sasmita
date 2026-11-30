package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/tools/discovery"
)

// metaToolProvider emits a synthesized call_tool envelope on its first turn so
// the fallback gate can be observed even when the model never saw meta-tools.
type metaToolProvider struct {
	calls int
	tools [][]model.ToolDefinition
}

func (p *metaToolProvider) Name() string { return "fake" }

func (p *metaToolProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.tools = append(p.tools, append([]model.ToolDefinition(nil), req.Tools...))
	p.calls++
	if p.calls == 1 {
		emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
			ID: "c1", Name: "call_tool",
			Input: json.RawMessage(`{"name":"calculator","args":{"expression":"6*7"}}`),
		}})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "done"})
	return nil
}

func newMetaToolEngine(t *testing.T) (agent.Engine, *metaToolProvider, *discovery.Service) {
	t.Helper()
	registry := tools.New(tools.Config{ArtifactsDir: t.TempDir()})
	disc := discovery.New(registry, discovery.DispatcherConfig{})
	provider := &metaToolProvider{}
	eng := agent.New(agent.Config{
		Provider: provider, Tools: registry, Discovery: disc,
		NewID: func() string { return "id" },
	})
	return eng, provider, disc
}

func runMetaToolRequest(t *testing.T, eng agent.Engine, conversationID string, limited bool) []domain.AgentSignal {
	t.Helper()
	var signals []domain.AgentSignal
	if _, err := eng.Run(context.Background(), agent.Request{
		ConversationID: conversationID, RunID: "run-1", ModelRef: "fake",
		LimitedSupport: limited,
		History:        []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute")}},
	}, func(sig domain.AgentSignal) { signals = append(signals, sig) }); err != nil {
		t.Fatal(err)
	}
	return signals
}

// A limited-support run neither offers meta-tools nor advances discovery state
// when a stale envelope arrives.
func TestLimitedSupportRunKeepsDiscoveryIndexed(t *testing.T) {
	eng, provider, disc := newMetaToolEngine(t)
	const conv = "conv-limited"
	signals := runMetaToolRequest(t, eng, conv, true)

	if got := disc.StageOf(conv, "calculator"); got != discovery.StageIndexed {
		t.Fatalf("stage = %s, want %s", got, discovery.StageIndexed)
	}
	for _, defs := range provider.tools {
		for _, def := range defs {
			if def.Name == "call_tool" || def.Name == "find_tools" {
				t.Fatalf("limited run offered meta-tool %q", def.Name)
			}
		}
	}
	var refused bool
	for _, sig := range signals {
		if sig.Kind == domain.AgentToolFailed && strings.Contains(sig.Tool.Error, "limited support") {
			refused = true
		}
	}
	if !refused {
		t.Fatal("limited run did not refuse the stale meta-tool call")
	}
}

// A normal run may discover through call_tool; the stage guard records it.
func TestNormalRunAdvancesDiscoveryToDiscovered(t *testing.T) {
	eng, provider, disc := newMetaToolEngine(t)
	const conv = "conv-normal"
	runMetaToolRequest(t, eng, conv, false)

	if got := disc.StageOf(conv, "calculator"); got != discovery.StageDiscovered {
		t.Fatalf("stage = %s, want %s", got, discovery.StageDiscovered)
	}
	var offered bool
	for _, defs := range provider.tools {
		for _, def := range defs {
			if def.Name == "call_tool" {
				offered = true
			}
		}
	}
	if !offered {
		t.Fatal("normal run did not offer the call_tool meta-tool")
	}
}
