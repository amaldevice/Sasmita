package tools

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/websearch"
)

type fakeWebSearchUsage struct {
	runs []WebSearchUsage
}

func (f *fakeWebSearchUsage) RecordWebSearch(_ context.Context, runID string, u WebSearchUsage) error {
	f.runs = append(f.runs, u)
	return nil
}

func TestWebSearchToolRecordsSuccessAndFailure(t *testing.T) {
	usage := &fakeWebSearchUsage{}
	svc := &fakeWebSearch{provider: "tavily", results: []websearch.Result{{Title: "A", URL: "https://example.com/a"}}}
	r := New(Config{WebSearch: svc, WebSearchUsage: usage})
	ctx := WithScope(context.Background(), Scope{RunID: "run-1", Mode: "riset"})
	args, _ := json.Marshal(map[string]string{"query": "x"})
	if _, err := r.Execute(ctx, model.ToolCall{Name: "websearch", Input: args}); err != nil {
		t.Fatal(err)
	}
	if len(usage.runs) != 1 || usage.runs[0].Outcome != "success" || usage.runs[0].Results != 1 || usage.runs[0].Egress != "network" {
		t.Fatalf("usage = %+v", usage.runs)
	}

	failing := New(Config{
		WebSearch:      &fakeWebSearch{err: &websearch.Error{Kind: websearch.ErrorQuota}},
		WebSearchUsage: usage,
	})
	if _, err := failing.Execute(ctx, model.ToolCall{Name: "websearch", Input: args}); err != nil {
		t.Fatal(err)
	}
	if len(usage.runs) != 2 || usage.runs[1].Outcome != "quota" || usage.runs[1].Results != 0 {
		t.Fatalf("usage = %+v", usage.runs)
	}
}
