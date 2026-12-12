package integration_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	ctxbuild "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam 1: canonical history keeps the assistant tool_use and user tool_result
// turns byte-identical for active context replay (ADR-0001). Since #233 the
// chat thread read model also carries those intermediate Turns (the UI renders
// them as a timeline, never as empty bubbles or repeated Answer headings).
func TestSeam1ToolPairMessagesStayOutOfConversationReadModel(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	svc := appsvc.New(store, appsvc.Config{DefaultModel: "gpt-test"})
	conv, err := svc.CreateConversation(ctx, "", "Tool replay", "chat")
	if err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	toolUse := json.RawMessage(`{"type":"tool_use","id":"tu-1","name":"calculator","input":{"expression":"1+1"}}`)
	toolResult := json.RawMessage(`{"type":"tool_result","tool_use_id":"tu-1","content":"2"}`)
	records := []domain.Message{
		{ID: "u1", Role: domain.RoleUser, Content: domain.TextContent("compute for me")},
		{ID: "a1", Role: domain.RoleAssistant, Content: []domain.ContentPart{{Type: "tool_use", Raw: toolUse}}},
		{ID: "u2", Role: domain.RoleUser, Content: []domain.ContentPart{{Type: "tool_result", Raw: toolResult}}},
		{ID: "a2", Role: domain.RoleAssistant, Content: domain.TextContent("The answer is 2.")},
	}
	for i := range records {
		records[i].ConversationID = conv.ID
		records[i].CreatedAt = now
		if err := store.AddMessage(ctx, &records[i]); err != nil {
			t.Fatal(err)
		}
	}

	detail, err := svc.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Messages) != 4 {
		t.Fatalf("read model = %+v, want prompt, intermediate tool pair, and answer (#233)", detail.Messages)
	}
	if detail.Messages[0].Role != domain.RoleUser || detail.Messages[0].Text() != "compute for me" {
		t.Fatalf("first read-model message = %+v", detail.Messages[0])
	}
	if detail.Messages[1].Role != domain.RoleAssistant || len(detail.Messages[1].Content) == 0 || detail.Messages[1].Content[0].Type != "tool_use" {
		t.Fatalf("intermediate assistant message = %+v, want tool_use turn", detail.Messages[1])
	}
	if detail.Messages[2].Role != domain.RoleUser || len(detail.Messages[2].Content) == 0 || detail.Messages[2].Content[0].Type != "tool_result" {
		t.Fatalf("tool-result message = %+v, want tool_result turn", detail.Messages[2])
	}
	if detail.Messages[3].Role != domain.RoleAssistant || detail.Messages[3].Text() != "The answer is 2." {
		t.Fatalf("final read-model message = %+v", detail.Messages[3])
	}

	canonical, err := store.ListMessages(ctx, conv.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(canonical) != 4 {
		t.Fatalf("canonical messages = %d, want 4: %+v", len(canonical), canonical)
	}
	if canonical[1].Content[0].Type != "tool_use" || canonical[2].Content[0].Type != "tool_result" {
		t.Fatalf("canonical tool pair changed: %+v / %+v", canonical[1], canonical[2])
	}

	req := ctxbuild.Builder{}.Build(conv.ID, "gpt-test", "r1", canonical)
	var sawUse, sawResult bool
	for _, m := range req.Messages {
		for _, block := range m.Blocks {
			var probe struct {
				Type string `json:"type"`
			}
			if json.Unmarshal(block, &probe) != nil {
				continue
			}
			sawUse = sawUse || probe.Type == "tool_use"
			sawResult = sawResult || probe.Type == "tool_result"
		}
	}
	if !sawUse || !sawResult {
		t.Fatalf("active context lost the tool pair: %+v", req.Messages)
	}
}
