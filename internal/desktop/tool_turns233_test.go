package desktop_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
)

// #233: intermediate Turns reach the UI read model separately and in order:
// assistant text, thinking, tool call, then its result, then the final answer.
func TestBindingsConversationProjectsIntermediateTurns233(t *testing.T) {
	bindings, store := usageBindingService(t)
	ctx := t.Context()
	now := time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)
	toolUse := json.RawMessage(`{"type":"tool_use","id":"tu-1","name":"calculator","input":{"expression":"1+1"}}`)
	toolResult := json.RawMessage(`{"type":"tool_result","tool_use_id":"tu-1","content":"2"}`)
	records := []domain.Message{
		{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute for me")},
		{ID: "a1", Role: domain.RoleAssistant, Content: []domain.ContentPart{
			{Type: "thinking", Raw: json.RawMessage(`{"type":"thinking","thinking":"need to compute"}`)},
			{Type: "text", Raw: json.RawMessage(`{"type":"text","text":"Let me compute."}`)},
			{Type: "tool_use", Raw: toolUse},
		}},
		{ID: "u2", Role: domain.RoleUser, Content: []domain.ContentPart{{Type: "tool_result", Raw: toolResult}}},
		{ID: "a2", Role: domain.RoleAssistant, Content: domain.TextContent("The answer is 2.")},
	}
	for i := range records {
		records[i].ConversationID = "c1"
		records[i].CreatedAt = now
		if err := store.AddMessage(ctx, &records[i]); err != nil {
			t.Fatal(err)
		}
	}

	detail, err := bindings.GetConversation(ctx, "c1")
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Messages) != 4 {
		t.Fatalf("messages = %d, want prompt, intermediate turn, tool result, answer: %+v", len(detail.Messages), detail.Messages)
	}
	mid := detail.Messages[1]
	if !strings.Contains(mid.Text, "Let me compute.") {
		t.Fatalf("intermediate text = %q, want its own text", mid.Text)
	}
	if !strings.Contains(mid.Reasoning, "need to compute") {
		t.Fatalf("intermediate reasoning = %q, want thinking", mid.Reasoning)
	}
	if len(mid.Tools) != 1 || mid.Tools[0].Kind != "tool_use" || mid.Tools[0].CallID != "tu-1" || mid.Tools[0].Name != "calculator" {
		t.Fatalf("intermediate tools = %+v, want calculator call tu-1", mid.Tools)
	}
	if !strings.Contains(string(mid.Tools[0].Input), `"expression":"1+1"`) {
		t.Fatalf("tool input = %s, want arguments", mid.Tools[0].Input)
	}
	res := detail.Messages[2]
	if len(res.Tools) != 1 || res.Tools[0].Kind != "tool_result" || res.Tools[0].CallID != "tu-1" || res.Tools[0].Content != "2" {
		t.Fatalf("result tools = %+v, want result 2 for tu-1", res.Tools)
	}
	if detail.Messages[3].Text != "The answer is 2." {
		t.Fatalf("final answer = %+v", detail.Messages[3])
	}
}
