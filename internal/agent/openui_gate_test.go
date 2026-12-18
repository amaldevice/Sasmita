package agent_test

import (
	"context"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/agent"
	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

type captureSystemProvider struct {
	kind       string
	lastSystem string
}

func (p *captureSystemProvider) Name() string         { return "capture" }
func (p *captureSystemProvider) ProviderKind() string { return p.kind }
func (p *captureSystemProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	for _, m := range req.Messages {
		if m.Role == "system" {
			p.lastSystem = m.Content
			break
		}
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "ok"})
	return nil
}

func TestOpenUILangPromptRespectsLimitedSupportGateAndACPRouting(t *testing.T) {
	userHistory := []domain.Message{{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("halo")}}

	// 1. Standard (non-ACP) model without LimitedSupport keeps StaticSystemPrompt (no OpenUI inline prompt).
	native := &captureSystemProvider{kind: model.ProviderOpenAICompatible}
	eng := agent.New(agent.Config{Provider: native, NewID: func() string { return "id" }})
	if _, err := eng.Run(context.Background(), agent.Request{
		ConversationID: "c-native", RunID: "r-native", ModelRef: "m1",
		ProviderKind: model.ProviderOpenAICompatible, History: userHistory,
	}, func(domain.AgentSignal) {}); err != nil {
		t.Fatal(err)
	}
	if native.lastSystem != ctxlayout.StaticSystemPrompt {
		t.Fatalf("native system prompt = %q, want StaticSystemPrompt", native.lastSystem)
	}

	// 2. ACP provider without LimitedSupport receives BasicSystemPrompt + OpenUIInlinePrompt.
	acpOK := &captureSystemProvider{kind: model.ProviderACP}
	engACP := agent.New(agent.Config{Provider: acpOK, NewID: func() string { return "id" }})
	if _, err := engACP.Run(context.Background(), agent.Request{
		ConversationID: "c-acp", RunID: "r-acp", ModelRef: "claude-acp",
		ProviderKind: model.ProviderACP, History: userHistory,
	}, func(domain.AgentSignal) {}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(acpOK.lastSystem, "openui-lang") || !strings.Contains(acpOK.lastSystem, "UIBlock(") {
		t.Fatalf("ACP system prompt missing OpenUI Lang spec: %q", acpOK.lastSystem)
	}

	// 3. LimitedSupport model (even on ACP) NEVER receives OpenUI Lang or visual-first instructions.
	acpLimited := &captureSystemProvider{kind: model.ProviderACP}
	engLimited := agent.New(agent.Config{Provider: acpLimited, NewID: func() string { return "id" }})
	if _, err := engLimited.Run(context.Background(), agent.Request{
		ConversationID: "c-lim", RunID: "r-lim", ModelRef: "local-small",
		ProviderKind: model.ProviderACP, LimitedSupport: true, History: userHistory,
	}, func(domain.AgentSignal) {}); err != nil {
		t.Fatal(err)
	}
	if acpLimited.lastSystem != ctxlayout.BasicSystemPrompt {
		t.Fatalf("LimitedSupport system prompt = %q, want %q", acpLimited.lastSystem, ctxlayout.BasicSystemPrompt)
	}
	if strings.Contains(acpLimited.lastSystem, "openui-lang") {
		t.Fatalf("LimitedSupport prompt unexpectedly leaked OpenUI Lang: %q", acpLimited.lastSystem)
	}
}
