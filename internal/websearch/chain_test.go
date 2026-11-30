package websearch

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeProvider struct {
	id       string
	needsKey bool
	results  []Result
	err      error
	calls    *[]string
}

func (f fakeProvider) ID() string     { return f.id }
func (f fakeProvider) NeedsKey() bool { return f.needsKey }
func (f fakeProvider) Search(_ context.Context, _ Query, _ string) ([]Result, error) {
	if f.calls != nil {
		*f.calls = append(*f.calls, f.id)
	}
	return f.results, f.err
}

func TestChainFallbackAndDedupe(t *testing.T) {
	var calls []string
	chain := New([]Provider{
		fakeProvider{id: "tinysearch", needsKey: true, err: &ProviderError{Kind: ErrorQuota, Status: 429}, calls: &calls},
		fakeProvider{id: "tavily", needsKey: true, results: []Result{
			{Title: "A", URL: "https://example.com/a/", Excerpt: "first"},
			{Title: "A again", URL: "https://EXAMPLE.com/a", Excerpt: "duplicate"},
			{Title: "B", URL: "https://example.com/b?x=1#frag", Published: "2026-11-29T10:00:00Z"},
		}, calls: &calls},
		fakeProvider{id: "exa", needsKey: true, results: []Result{{Title: "C", URL: "https://example.com/c"}}, calls: &calls},
	}, map[string]string{"tinysearch": "key", "tavily": "key", "exa": "key"}, nil)

	id, results, err := chain.Search(context.Background(), Query{Text: "x", NumResults: 5})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if id != "tavily" {
		t.Fatalf("provider = %q, want tavily", id)
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2 after dedupe", len(results))
	}
	if results[0].Provider != "tavily" || results[0].Excerpt != "first" {
		t.Fatalf("first result = %+v", results[0])
	}
	if results[1].URL != "https://example.com/b?x=1#frag" || results[1].Published != "2026-11-29" {
		t.Fatalf("second result = %+v", results[1])
	}
	if len(calls) != 2 || calls[0] != "tinysearch" || calls[1] != "tavily" {
		t.Fatalf("calls = %v, want tinysearch then tavily", calls)
	}
}

func TestChainCooldownSkipsProvider(t *testing.T) {
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	var calls []string
	failing := fakeProvider{id: "tavily", needsKey: true, err: &ProviderError{Kind: ErrorQuota, Status: 429}, calls: &calls}
	working := fakeProvider{id: "tavily-2", needsKey: false, results: []Result{{Title: "ok", URL: "https://example.com/ok"}}, calls: &calls}
	chain := New([]Provider{failing, working}, map[string]string{"tavily": "key"}, nil)
	chain.SetNow(func() time.Time { return now })

	if _, _, err := chain.Search(context.Background(), Query{Text: "x"}); err != nil {
		t.Fatalf("first search failed: %v", err)
	}
	if _, _, err := chain.Search(context.Background(), Query{Text: "x"}); err != nil {
		t.Fatalf("second search failed: %v", err)
	}
	if len(calls) != 3 {
		t.Fatalf("calls = %v, want failing once and working twice", calls)
	}
	if calls[1] != "tavily-2" || calls[2] != "tavily-2" {
		t.Fatalf("cooled provider was called again: %v", calls)
	}
}

func TestChainAllFailedUsesMostActionableKind(t *testing.T) {
	chain := New([]Provider{
		fakeProvider{id: "a", err: &ProviderError{Kind: ErrorQuota, Status: 429}},
		fakeProvider{id: "b", err: &ProviderError{Kind: ErrorAuth, Status: 401}},
	}, nil, nil)
	_, _, err := chain.Search(context.Background(), Query{Text: "x"})
	var se *Error
	if !errors.As(err, &se) || se.Kind != ErrorAuth {
		t.Fatalf("error = %v, want auth kind", err)
	}
}

func TestChainSkipsProviderWithoutKey(t *testing.T) {
	var calls []string
	chain := New([]Provider{
		fakeProvider{id: "a", needsKey: true, calls: &calls},
		fakeProvider{id: "b", needsKey: false, results: []Result{{Title: "ok", URL: "https://example.com/ok"}}, calls: &calls},
	}, nil, nil)
	id, _, err := chain.Search(context.Background(), Query{Text: "x"})
	if err != nil || id != "b" {
		t.Fatalf("id=%q err=%v, want b", id, err)
	}
	if len(calls) != 1 || calls[0] != "b" {
		t.Fatalf("calls = %v, want only b", calls)
	}
}

func TestClassifyNetworkError(t *testing.T) {
	if got := Classify(errors.New("dial tcp: failed")); got != ErrorNetwork {
		t.Fatalf("Classify = %q, want network", got)
	}
}
