package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/websearch"
)

type fakeSearchProvider struct {
	id       string
	needsKey bool
	results  []websearch.Result
	err      error
	calls    *int
	search   func() ([]websearch.Result, error)
}

func (p fakeSearchProvider) ID() string     { return p.id }
func (p fakeSearchProvider) NeedsKey() bool { return p.needsKey }
func (p fakeSearchProvider) Search(_ context.Context, _ websearch.Query, _ string) ([]websearch.Result, error) {
	if p.calls != nil {
		*p.calls++
	}
	if p.search != nil {
		return p.search()
	}
	return p.results, p.err
}

func webSearchFixture(t *testing.T) (*repositories.Store, *appsvc.WebSearchService, *memorySecrets) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(t.TempDir() + "/sasmita.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	for i, id := range []string{"tinysearch", "searxng", "exa-mcp"} {
		row := &domain.WebSearchProvider{ID: id, Position: i, Enabled: true, SecretRef: "sasmita-websearch-" + id, CreatedAt: now, UpdatedAt: now}
		if id != "tinysearch" {
			row.SecretRef = ""
		}
		if err := store.CreateWebSearchProvider(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	secrets := &memorySecrets{values: map[string]string{"sasmita-websearch-tinysearch": "key"}}
	service := appsvc.NewWebSearchService(store, secrets)
	return store, service, secrets
}

// Seam 1: config rows become an ordered chain; a failed BYOK provider falls
// through to the keyless local provider before the shared keyless fallback.
func TestSeam1WebSearchChainFromConfig(t *testing.T) {
	ctx := context.Background()
	_, service, _ := webSearchFixture(t)
	exaCalls := 0
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		switch id {
		case "tinysearch":
			return fakeSearchProvider{id: id, needsKey: true, err: &websearch.ProviderError{Kind: websearch.ErrorQuota, Status: 429}}
		case "searxng":
			return fakeSearchProvider{id: id, results: []websearch.Result{
				{Title: "A", URL: "https://example.com/a/", Excerpt: "first"},
				{Title: "dup", URL: "https://EXAMPLE.com/a", Excerpt: "duplicate"},
				{Title: "B", URL: "https://example.com/b"},
			}}
		case "exa-mcp":
			return fakeSearchProvider{id: id, calls: &exaCalls, results: []websearch.Result{{Title: "late", URL: "https://example.com/late"}}}
		}
		return nil
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	provider, results, err := service.Search(ctx, websearch.Query{Text: "x", NumResults: 10})
	if err != nil {
		t.Fatal(err)
	}
	if provider != "searxng" || len(results) != 2 || results[0].Provider != "searxng" {
		t.Fatalf("provider=%q results=%+v", provider, results)
	}
	if exaCalls != 0 {
		t.Fatalf("shared keyless fallback was called %d times", exaCalls)
	}
}

// Seam 1: when every provider fails, the most actionable kind wins.
func TestSeam1WebSearchAllFailed(t *testing.T) {
	ctx := context.Background()
	_, service, _ := webSearchFixture(t)
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		kind := websearch.ErrorQuota
		if id == "tinysearch" {
			kind = websearch.ErrorAuth
		}
		return fakeSearchProvider{id: id, needsKey: id == "tinysearch", err: &websearch.ProviderError{Kind: kind, Status: 401}}
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	_, _, err := service.Search(ctx, websearch.Query{Text: "x", NumResults: 10})
	var se *websearch.Error
	if !asWebSearchError(err, &se) || se.Kind != websearch.ErrorAuth {
		t.Fatalf("error = %v, want auth kind", err)
	}
}

func asWebSearchError(err error, target **websearch.Error) bool {
	if se, ok := err.(*websearch.Error); ok {
		*target = se
		return true
	}
	return false
}

// Seam 1: the run budget is enforced through the tool registry with a real
// Mode-scoped context, after the chain is built from config.
func TestSeam1WebSearchToolBudget(t *testing.T) {
	ctx := context.Background()
	_, service, _ := webSearchFixture(t)
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		return fakeSearchProvider{id: id, needsKey: id == "tinysearch", results: []websearch.Result{{Title: "ok", URL: "https://example.com/ok"}}}
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	registry := tools.New(tools.Config{WebSearch: service})
	runCtx := tools.WithScope(ctx, tools.Scope{RunID: "run-web", Mode: "chat"})
	args, _ := json.Marshal(map[string]string{"query": "x"})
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
		if i < 2 && payload.Error != nil {
			t.Fatalf("call %d failed early: %+v", i, payload.Error)
		}
		if i == 2 && (payload.Error == nil || payload.Error.Kind != "quota") {
			t.Fatalf("call %d should report budget exhaustion: %+v", i, payload.Error)
		}
	}
}

// Seam 1: Test connection uses one provider without changing the live chain.
func TestSeam1WebSearchTestConnection(t *testing.T) {
	ctx := context.Background()
	store, service, _ := webSearchFixture(t)
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		return fakeSearchProvider{id: id, needsKey: id == "tinysearch", results: []websearch.Result{{Title: "ok", URL: "https://example.com/ok"}}}
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	bindings := desktop.NewServiceWithProviders(nil, nil)
	bindings.SetWebSearch(service, store, &memorySecrets{values: map[string]string{"sasmita-websearch-tinysearch": "key"}})
	result, err := bindings.TestWebSearchProvider(ctx, "tinysearch")
	if err != nil || !result.OK {
		t.Fatalf("test result = %+v, err %v", result, err)
	}
}

// A SearXNG base URL change must revoke websearch grants by changing the
// chain identity used by the approval coordinator.
func TestSeam1ChainHashTracksBaseURL(t *testing.T) {
	ctx := context.Background()
	store, service, _ := webSearchFixture(t)
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := service.ChainHash()
	row, err := store.GetWebSearchProvider(ctx, "searxng")
	if err != nil {
		t.Fatal(err)
	}
	row.BaseURL = "http://127.0.0.1:9999"
	if err := store.UpdateWebSearchProvider(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if after := service.ChainHash(); after == before {
		t.Fatal("chain hash did not change with SearXNG base URL")
	}
}
