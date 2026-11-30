package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/usage"
	"github.com/amaldevice/sasmita/internal/websearch"
)

// Seam 1: recorded calls flow from the tool registry through the application
// service into the usage read model, including degraded outcomes.
func TestSeam1WebSearchUsageFromToolToReport(t *testing.T) {
	ctx := context.Background()
	store, service, _ := webSearchFixture(t)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "conv-usage", ProjectID: "p1", Title: "usage", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateRun(ctx, &domain.Run{
		ID: "run-usage", ConversationID: "conv-usage", Status: domain.RunQueued,
		ModelRef: "m", ModeID: "chat", StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	attempt := 0
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		return fakeSearchProvider{id: id, needsKey: id == "tinysearch", search: func() ([]websearch.Result, error) {
			attempt++
			if attempt == 1 {
				return []websearch.Result{{Title: "A", URL: "https://example.com/a"}}, nil
			}
			return nil, &websearch.ProviderError{Kind: websearch.ErrorQuota, Status: 429}
		}}
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	registry := tools.New(tools.Config{WebSearch: service, WebSearchUsage: service})
	runCtx := tools.WithScope(ctx, tools.Scope{RunID: "run-usage", Mode: "chat"})
	args, _ := json.Marshal(map[string]string{"query": "do not persist this text"})
	for i := 0; i < 3; i++ {
		out, err := registry.Execute(runCtx, model.ToolCall{Name: "websearch", Input: args})
		if err != nil {
			t.Fatal(err)
		}
		var payload struct {
			Error *struct {
				Kind string `json:"kind"`
			} `json:"error"`
		}
		if err := json.Unmarshal([]byte(out.Output), &payload); err != nil {
			t.Fatal(err)
		}
		if i == 2 && (payload.Error == nil || payload.Error.Kind != "quota") {
			t.Fatalf("third call = %+v, want budget exhaustion", payload.Error)
		}
	}
	records, err := store.ListWebSearchUsageRecords(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 3 {
		t.Fatalf("records = %d, want 3", len(records))
	}
	if records[0].Outcome != usage.OutcomeSuccess || records[0].Results != 1 || records[0].ProviderID != "tinysearch" {
		t.Fatalf("first record = %+v", records[0])
	}
	if records[1].Outcome != usage.OutcomeQuota {
		t.Fatalf("second record = %+v", records[1])
	}
	if records[2].Outcome != usage.OutcomeBudget {
		t.Fatalf("third record = %+v", records[2])
	}
	providers, days := usage.AggregateWebSearch(records)
	if len(providers) != 2 || providers[0].Calls != 1 || providers[0].Success != 1 {
		t.Fatalf("providers = %+v", providers)
	}
	if providers[1].Key != "unknown" || providers[1].Calls != 2 || providers[1].Quota != 1 || providers[1].Budget != 1 {
		t.Fatalf("degraded provider rows = %+v", providers[1])
	}
	if len(days) != 1 || days[0].Success != 1 {
		t.Fatalf("days = %+v", days)
	}
}
