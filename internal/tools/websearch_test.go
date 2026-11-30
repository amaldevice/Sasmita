package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/websearch"
)

type fakeWebSearch struct {
	gotQuery websearch.Query
	provider string
	results  []websearch.Result
	err      error
}

func (f *fakeWebSearch) Search(_ context.Context, q websearch.Query) (string, []websearch.Result, error) {
	f.gotQuery = q
	return f.provider, f.results, f.err
}

func TestWebSearchToolContract(t *testing.T) {
	fake := &fakeWebSearch{provider: "tavily", results: []websearch.Result{
		{Title: "A", URL: "https://example.com/a", Excerpt: "first"},
		{Title: "B", URL: "https://example.com/b", Excerpt: "second"},
	}}
	r := New(Config{WebSearch: fake})
	args, _ := json.Marshal(map[string]any{"query": "latest rules", "numResults": 5, "recency": "week"})
	out, err := r.Execute(context.Background(), model.ToolCall{Name: "websearch", Input: args})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Output) > webSearchOutputCap {
		t.Fatalf("output = %d bytes, cap %d", len(out.Output), webSearchOutputCap)
	}
	var payload webSearchOutput
	if err := json.Unmarshal([]byte(out.Output), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Query != "latest rules" || payload.Provider != "tavily" || len(payload.Results) != 2 {
		t.Fatalf("payload = %+v", payload)
	}
	if payload.Provenance != UntrustedWebDataProvenance {
		t.Fatalf("provenance = %q, want untrusted_web_data", payload.Provenance)
	}
	if fake.gotQuery.NumResults != 5 || fake.gotQuery.Recency != "week" {
		t.Fatalf("query = %+v", fake.gotQuery)
	}
}

func TestWebSearchToolErrorIsJSON(t *testing.T) {
	r := New(Config{WebSearch: &fakeWebSearch{err: &websearch.Error{Kind: websearch.ErrorQuota, Message: "all web search providers failed"}}})
	args, _ := json.Marshal(map[string]string{"query": "x"})
	out, err := r.Execute(context.Background(), model.ToolCall{Name: "websearch", Input: args})
	if err != nil {
		t.Fatalf("provider failure must not be a Go error: %v", err)
	}
	var payload webSearchOutput
	if err := json.Unmarshal([]byte(out.Output), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Error == nil || payload.Error.Kind != "quota" || len(payload.Results) != 0 {
		t.Fatalf("payload = %+v", payload)
	}
}

func TestWebSearchToolRejectsBadInput(t *testing.T) {
	r := New(Config{WebSearch: &fakeWebSearch{}})
	for _, query := range []string{"", "line one\nline two", "read /Users/me/secret", "file:///etc/passwd"} {
		args, _ := json.Marshal(map[string]string{"query": query})
		if _, err := r.Execute(context.Background(), model.ToolCall{Name: "websearch", Input: args}); err == nil {
			t.Errorf("query %q should be rejected", query)
		}
	}
}

func TestWebSearchToolFitsOutputCap(t *testing.T) {
	results := make([]websearch.Result, 10)
	for i := range results {
		results[i] = websearch.Result{
			Title: "Result", URL: "https://example.com/" + string(rune('a'+i)),
			Excerpt: strings.Repeat("x", 600),
		}
	}
	r := New(Config{WebSearch: &fakeWebSearch{provider: "tavily", results: results}})
	args, _ := json.Marshal(map[string]any{"query": "x", "numResults": 10})
	out, err := r.Execute(context.Background(), model.ToolCall{Name: "websearch", Input: args})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Output) > webSearchOutputCap {
		t.Fatalf("output = %d bytes, cap %d", len(out.Output), webSearchOutputCap)
	}
	var payload webSearchOutput
	if err := json.Unmarshal([]byte(out.Output), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Results) != 10 {
		t.Fatalf("results = %d, want 10 (never drop results)", len(payload.Results))
	}
}

func TestWebSearchToolRegisteredWithoutService(t *testing.T) {
	r := New(Config{})
	if _, ok := r.Spec("websearch"); !ok {
		t.Fatal("websearch tool must always be registered")
	}
	args, _ := json.Marshal(map[string]string{"query": "x"})
	out, err := r.Execute(context.Background(), model.ToolCall{Name: "websearch", Input: args})
	if err != nil {
		t.Fatal(err)
	}
	var payload webSearchOutput
	if err := json.Unmarshal([]byte(out.Output), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Error == nil || payload.Error.Kind != "config" {
		t.Fatalf("payload = %+v, want config error", payload)
	}
}
