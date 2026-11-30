package integration_test

import (
	"context"
	"encoding/json"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/usage"
	"github.com/amaldevice/sasmita/internal/websearch"
)

// BYOK fails with quota once, then the keyless SearXNG tier answers every call.
// Health churn must not move the hash that binds web search grants.
func TestChainHealthFallbackWithStableHashAcrossSearches(t *testing.T) {
	ctx := context.Background()
	store, service, _ := webSearchFixture(t)
	tinyCalls, searxCalls, exaCalls := 0, 0, 0
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		switch id {
		case "tinysearch":
			return fakeSearchProvider{id: id, needsKey: true, calls: &tinyCalls,
				err: &websearch.ProviderError{Kind: websearch.ErrorQuota, Status: 429}}
		case "searxng":
			return fakeSearchProvider{id: id, calls: &searxCalls,
				results: []websearch.Result{{Title: "local", URL: "https://example.com/local"}}}
		case "exa-mcp":
			return fakeSearchProvider{id: id, calls: &exaCalls,
				results: []websearch.Result{{Title: "remote", URL: "https://example.com/remote"}}}
		}
		return nil
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := service.ChainHash()
	for i := 0; i < 2; i++ {
		provider, results, err := service.Search(ctx, websearch.Query{Text: "x"})
		if err != nil || provider != "searxng" || len(results) != 1 {
			t.Fatalf("search %d: provider=%q results=%v err=%v", i, provider, results, err)
		}
	}
	if tinyCalls != 1 || searxCalls != 2 || exaCalls != 0 {
		t.Fatalf("calls: tiny=%d searx=%d exa=%d, want 1/2/0", tinyCalls, searxCalls, exaCalls)
	}
	if service.ChainHash() != before {
		t.Fatal("cooldown changed the grant-binding chain hash")
	}

	// Changing only SearXNG resets its health; TinySearch keeps its cooldown.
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
	if service.ChainHash() == before {
		t.Fatal("base URL change did not change chain hash")
	}
	provider, _, err := service.Search(ctx, websearch.Query{Text: "x"})
	if err != nil || provider != "searxng" {
		t.Fatalf("search after identity change: provider=%q err=%v", provider, err)
	}
	if tinyCalls != 1 {
		t.Fatalf("unrelated identity change reset TinySearch cooldown: calls=%d", tinyCalls)
	}
}

func TestChainHealthCooldownExpiryThroughService(t *testing.T) {
	ctx := context.Background()
	_, service, _ := webSearchFixture(t)
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	service.SetNow(func() time.Time { return now })
	tinyCalls, searxCalls := 0, 0
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		switch id {
		case "tinysearch":
			return fakeSearchProvider{id: id, needsKey: true, calls: &tinyCalls, search: func() ([]websearch.Result, error) {
				if tinyCalls == 1 {
					return nil, &websearch.ProviderError{Kind: websearch.ErrorTransient, Status: 503}
				}
				return []websearch.Result{{Title: "tiny", URL: "https://example.com/tiny"}}, nil
			}}
		case "searxng":
			return fakeSearchProvider{id: id, calls: &searxCalls,
				results: []websearch.Result{{Title: "local", URL: "https://example.com/local"}}}
		}
		return nil
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := service.ChainHash()
	if provider, _, err := service.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("while cooling: provider=%q err=%v", provider, err)
	}

	now = now.Add(31 * time.Second)
	if provider, _, err := service.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "tinysearch" {
		t.Fatalf("after expiry: provider=%q err=%v, want tinysearch", provider, err)
	}
	if tinyCalls != 2 || searxCalls != 1 {
		t.Fatalf("calls: tiny=%d searx=%d, want 2/1", tinyCalls, searxCalls)
	}
	if service.ChainHash() != before {
		t.Fatal("cooldown expiry changed the chain hash")
	}
}

// A conversation allowance remains valid while only health changes, and dies
// exactly when the chain identity changes.
func TestChainHealthAllowanceFollowsIdentityNotHealth(t *testing.T) {
	ctx := context.Background()
	store, service, _ := webSearchFixture(t)
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		if id == "tinysearch" {
			return fakeSearchProvider{id: id, needsKey: true,
				err: &websearch.ProviderError{Kind: websearch.ErrorQuota, Status: 429}}
		}
		return fakeSearchProvider{id: id,
			results: []websearch.Result{{Title: "ok", URL: "https://example.com/" + id}}}
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	// Approvals reference runs and conversations by FK; seed the parents for
	// both the resolved approval and the later re-authorization attempt.
	seedAt := time.Now().UTC()
	if err := store.CreateProject(ctx, &domain.Project{
		ID: "proj-health", Name: "Health", CreatedAt: seedAt, UpdatedAt: seedAt,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{
		ID: "conv-health", ProjectID: "proj-health", Title: "health", ActiveModeID: "chat",
		CreatedAt: seedAt, UpdatedAt: seedAt,
	}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"run", "run-2"} {
		if err := store.CreateRun(ctx, &domain.Run{
			ID: id, ConversationID: "conv-health", Status: domain.RunQueued,
			ModelRef: "m", ModeID: "chat", StartedAt: seedAt,
		}); err != nil {
			t.Fatal(err)
		}
	}

	engine := policy.New()
	args := json.RawMessage(`{"query":"x"}`)
	if err := store.CreateApproval(ctx, &domain.Approval{
		ID: "apr-chain-health", RunID: "run", ConversationID: "conv-health", CallID: "call-1",
		ToolID: "websearch", Status: domain.ApprovalPending, Arguments: args,
		ArgsHash: policy.HashArguments(args), PolicyHash: engine.Snapshot().Hash,
		Action: "Cari web", Resource: "websearch", Impact: "query dikirim", Message: "Cari web?",
	}); err != nil {
		t.Fatal(err)
	}
	coordinator := runtime.NewApprovalCoordinator(store, engine)
	coordinator.SetWebSearchChainHash(service.ChainHash)
	if err := coordinator.Resolve(ctx, "apr-chain-health", domain.ApprovalAllowConversation, args); err != nil {
		t.Fatal(err)
	}
	req := runtime.ApprovalRequest{
		RunID: "run-2", ConversationID: "conv-health", CallID: "call-2", ToolID: "websearch", Arguments: args,
	}
	result, err := coordinator.Authorize(ctx, req)
	if err != nil || !result.Allowed {
		t.Fatalf("allowance did not apply: %+v err=%v", result, err)
	}

	if _, _, err := service.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	result, err = coordinator.Authorize(ctx, req)
	if err != nil || !result.Allowed {
		t.Fatalf("health churn invalidated allowance: %+v err=%v", result, err)
	}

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
	waitCtx, cancel := context.WithTimeout(ctx, 20*time.Millisecond)
	defer cancel()
	result, err = coordinator.Authorize(waitCtx, req)
	if err == nil || result.Allowed {
		t.Fatalf("allowance survived chain identity change: %+v err=%v", result, err)
	}
}

type chainHealthUsage struct {
	outcomes []string
}

func (r *chainHealthUsage) RecordWebSearch(_ context.Context, _ string, u tools.WebSearchUsage) error {
	r.outcomes = append(r.outcomes, u.Outcome)
	return nil
}

func chainHealthToolOutput(t *testing.T, out string) (provider string, failure *struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}) {
	t.Helper()
	var payload struct {
		Provider string `json:"provider"`
		Error    *struct {
			Kind    string `json:"kind"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatal(err)
	}
	return payload.Provider, payload.Error
}

// Randomized per-call errors must never push the tool past its Mode budget;
// exhaustion is reported as a quota error and recorded as OutcomeBudget.
func TestChainHealthBudgetExhaustionWithRandomErrors(t *testing.T) {
	ctx := context.Background()
	args, _ := json.Marshal(map[string]string{"query": "x"})
	for _, tc := range []struct {
		mode  string
		limit int
	}{
		{mode: "chat", limit: 2},
		{mode: "riset", limit: 6},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			_, service, _ := webSearchFixture(t)
			rng := rand.New(rand.NewSource(int64(tc.limit)))
			kinds := []websearch.ErrorKind{
				websearch.ErrorQuota, websearch.ErrorTransient, websearch.ErrorAuth, websearch.ErrorConfig,
			}
			service.SetProviderFactory(func(id, _ string) websearch.Provider {
				return fakeSearchProvider{id: id, needsKey: id == "tinysearch", search: func() ([]websearch.Result, error) {
					if rng.Intn(3) == 0 {
						return []websearch.Result{{Title: "ok", URL: "https://example.com/" + id}}, nil
					}
					return nil, &websearch.ProviderError{Kind: kinds[rng.Intn(len(kinds))], Status: 429}
				}}
			})
			if err := service.Refresh(ctx); err != nil {
				t.Fatal(err)
			}
			recorder := &chainHealthUsage{}
			registry := tools.New(tools.Config{WebSearch: service, WebSearchUsage: recorder})
			runCtx := tools.WithScope(ctx, tools.Scope{RunID: "run-budget-" + tc.mode, Mode: tc.mode})
			for i := 0; i <= tc.limit; i++ {
				out, err := registry.Execute(runCtx, model.ToolCall{Name: "websearch", Input: args})
				if err != nil {
					t.Fatal(err)
				}
				_, failure := chainHealthToolOutput(t, out.Output)
				exhausted := failure != nil && strings.Contains(failure.Message, "budget exhausted")
				if i < tc.limit && exhausted {
					t.Fatalf("call %d exhausted the budget early", i)
				}
				if i == tc.limit && (!exhausted || failure.Kind != "quota") {
					t.Fatalf("call %d should exhaust the budget: %+v", i, failure)
				}
			}
			if len(recorder.outcomes) != tc.limit+1 {
				t.Fatalf("usage records = %d, want %d", len(recorder.outcomes), tc.limit+1)
			}
			if recorder.outcomes[len(recorder.outcomes)-1] != usage.OutcomeBudget {
				t.Fatalf("last outcome = %q, want budget", recorder.outcomes[len(recorder.outcomes)-1])
			}
		})
	}
}

func TestChainHealthStickyDisableAcrossToolCalls(t *testing.T) {
	ctx := context.Background()
	_, service, _ := webSearchFixture(t)
	tinyCalls, searxCalls := 0, 0
	service.SetProviderFactory(func(id, _ string) websearch.Provider {
		switch id {
		case "tinysearch":
			return fakeSearchProvider{id: id, needsKey: true, calls: &tinyCalls,
				err: &websearch.ProviderError{Kind: websearch.ErrorAuth, Status: 401}}
		case "searxng":
			return fakeSearchProvider{id: id, calls: &searxCalls,
				results: []websearch.Result{{Title: "ok", URL: "https://example.com/ok"}}}
		}
		return nil
	})
	if err := service.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	registry := tools.New(tools.Config{WebSearch: service})
	runCtx := tools.WithScope(ctx, tools.Scope{RunID: "run-sticky", Mode: "chat"})
	args, _ := json.Marshal(map[string]string{"query": "x"})
	for i := 0; i < 2; i++ {
		out, err := registry.Execute(runCtx, model.ToolCall{Name: "websearch", Input: args})
		if err != nil {
			t.Fatal(err)
		}
		provider, failure := chainHealthToolOutput(t, out.Output)
		if failure != nil || provider != "searxng" {
			t.Fatalf("call %d: provider=%q failure=%+v", i, provider, failure)
		}
	}
	if tinyCalls != 1 || searxCalls != 2 {
		t.Fatalf("calls: tiny=%d searx=%d, want 1/2", tinyCalls, searxCalls)
	}
}
