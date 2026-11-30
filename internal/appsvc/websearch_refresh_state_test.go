package appsvc_test

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"github.com/amaldevice/sasmita/internal/websearch"
)

type chainHealthSecrets struct {
	mu     sync.Mutex
	values map[string]string
}

func (s *chainHealthSecrets) Get(_ context.Context, ref string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.values[ref], nil
}
func (s *chainHealthSecrets) Put(_ context.Context, ref, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.values[ref] = value
	return nil
}
func (s *chainHealthSecrets) Delete(_ context.Context, ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.values, ref)
	return nil
}

type chainHealthProvider struct {
	id       string
	needsKey bool
	err      error
	calls    *int
}

func (p chainHealthProvider) ID() string     { return p.id }
func (p chainHealthProvider) NeedsKey() bool { return p.needsKey }
func (p chainHealthProvider) Search(_ context.Context, _ websearch.Query, _ string) ([]websearch.Result, error) {
	if p.calls != nil {
		*p.calls++
	}
	if p.err != nil {
		return nil, p.err
	}
	return []websearch.Result{{Title: p.id, URL: "https://example.com/" + p.id}}, nil
}

func chainHealthFixture(t *testing.T) (*repositories.Store, *appsvc.WebSearchService, *chainHealthSecrets) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now().UTC()
	rows := []*domain.WebSearchProvider{
		{ID: "tinysearch", Position: 0, Enabled: true, SecretRef: "ref-tiny", CreatedAt: now, UpdatedAt: now},
		{ID: "searxng", Position: 1, Enabled: true, BaseURL: "http://127.0.0.1:8888", CreatedAt: now, UpdatedAt: now},
	}
	for _, row := range rows {
		if err := store.CreateWebSearchProvider(ctx, row); err != nil {
			t.Fatal(err)
		}
	}
	secrets := &chainHealthSecrets{values: map[string]string{"ref-tiny": "key-a"}}
	return store, appsvc.NewWebSearchService(store, secrets), secrets
}

func installChainHealthProviders(svc *appsvc.WebSearchService, errFor func(string) error) map[string]*int {
	counters := map[string]*int{}
	for _, id := range []string{"tinysearch", "searxng"} {
		n := 0
		counters[id] = &n
	}
	svc.SetProviderFactory(func(id, _ string) websearch.Provider {
		return chainHealthProvider{id: id, needsKey: id == "tinysearch", err: errFor(id), calls: counters[id]}
	})
	return counters
}

func authErrFor(id string) error {
	if id == "tinysearch" {
		return &websearch.ProviderError{Kind: websearch.ErrorAuth, Status: 401}
	}
	return nil
}

func TestRefreshPreservesStickyDisableWhenConfigUnchanged(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := chainHealthFixture(t)
	counters := installChainHealthProviders(svc, authErrFor)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"})
	if err != nil || provider != "searxng" {
		t.Fatalf("first search: provider=%q err=%v", provider, err)
	}
	if *counters["tinysearch"] != 1 {
		t.Fatalf("tinysearch calls = %d, want 1", *counters["tinysearch"])
	}

	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() != before {
		t.Fatal("unchanged config changed chain hash")
	}
	provider, _, err = svc.Search(ctx, websearch.Query{Text: "x"})
	if err != nil || provider != "searxng" {
		t.Fatalf("search after refresh: provider=%q err=%v", provider, err)
	}
	if *counters["tinysearch"] != 1 {
		t.Fatalf("sticky disable was dropped by refresh: calls=%d", *counters["tinysearch"])
	}
}

func TestRefreshWithExplicitResetPolicyClearsHealthWithoutChangingHash(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := chainHealthFixture(t)
	counters := installChainHealthProviders(svc, authErrFor)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.RefreshWithPolicy(ctx, websearch.HealthPolicyReset); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() != before {
		t.Fatal("resetting health changed chain hash")
	}
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if *counters["tinysearch"] != 2 {
		t.Fatalf("explicit reset did not re-enable provider: calls=%d", *counters["tinysearch"])
	}
}

func TestRefreshResetsHealthWhenProviderIdentityChanges(t *testing.T) {
	ctx := context.Background()
	store, svc, secrets := chainHealthFixture(t)
	counters := installChainHealthProviders(svc, authErrFor)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}

	row, err := store.GetWebSearchProvider(ctx, "tinysearch")
	if err != nil {
		t.Fatal(err)
	}
	row.SecretRef = "ref-tiny-2"
	if err := store.UpdateWebSearchProvider(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err := secrets.Put(ctx, "ref-tiny-2", "key-a"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() == before {
		t.Fatal("secret ref change did not change chain hash")
	}
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if *counters["tinysearch"] != 2 {
		t.Fatalf("changed identity did not reset health: calls=%d", *counters["tinysearch"])
	}
}

func TestChainHashIgnoresHealthChurnAndKeyRotation(t *testing.T) {
	ctx := context.Background()
	_, svc, secrets := chainHealthFixture(t)
	counters := installChainHealthProviders(svc, authErrFor)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if err := secrets.Put(ctx, "ref-tiny", "key-rotated"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() != before {
		t.Fatal("health or key rotation changed the grant-binding chain hash")
	}
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if *counters["tinysearch"] != 2 {
		t.Fatalf("key rotation did not clear the sticky disable: calls=%d", *counters["tinysearch"])
	}

	svc.ResetSessionHealth()
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if *counters["tinysearch"] != 3 {
		t.Fatalf("explicit reset did not clear sticky disable: calls=%d", *counters["tinysearch"])
	}
	if svc.ChainHash() != before {
		t.Fatal("explicit health reset changed the chain hash")
	}
}

func TestRefreshPreservesCooldownDeadlineAcrossUnchangedRefresh(t *testing.T) {
	ctx := context.Background()
	_, svc, _ := chainHealthFixture(t)
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	svc.SetNow(func() time.Time { return now })
	counters := installChainHealthProviders(svc, func(id string) error {
		if id == "tinysearch" {
			return &websearch.ProviderError{Kind: websearch.ErrorQuota, Status: 429, RetryAfter: 10 * time.Second}
		}
		return nil
	})
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("first search: provider=%q err=%v", provider, err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}

	now = now.Add(9 * time.Second)
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("before expiry: provider=%q err=%v", provider, err)
	}
	if *counters["tinysearch"] != 1 {
		t.Fatalf("cooldown lost across refresh: calls=%d", *counters["tinysearch"])
	}

	now = now.Add(2 * time.Second)
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("after expiry: provider=%q err=%v", provider, err)
	}
	if *counters["tinysearch"] != 2 {
		t.Fatalf("provider not retried after cooldown expiry: calls=%d", *counters["tinysearch"])
	}
	if svc.ChainHash() != before {
		t.Fatal("cooldown expiry changed the chain hash")
	}
}

func TestRefreshDerivesDisabledStateFromPersistedEnabled(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := chainHealthFixture(t)
	counters := installChainHealthProviders(svc, func(string) error { return nil })
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	row, err := store.GetWebSearchProvider(ctx, "tinysearch")
	if err != nil {
		t.Fatal(err)
	}
	row.Enabled = false
	if err := store.UpdateWebSearchProvider(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("disabled provider was attempted: provider=%q err=%v", provider, err)
	}
	if *counters["tinysearch"] != 0 {
		t.Fatalf("disabled provider calls = %d, want 0", *counters["tinysearch"])
	}

	row.Enabled = true
	if err := store.UpdateWebSearchProvider(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil {
		t.Fatal(err)
	}
	if *counters["tinysearch"] != 1 {
		t.Fatalf("re-enabled provider calls = %d, want 1", *counters["tinysearch"])
	}
}

// Rotating the resolved secret under an unchanged secretRef must let the new
// credential be tried; only the chain identity (and thus the grant hash) is
// grant-relevant.
func TestRefreshKeyRotationClearsCooldownWithoutChangingHash(t *testing.T) {
	ctx := context.Background()
	_, svc, secrets := chainHealthFixture(t)
	now := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	svc.SetNow(func() time.Time { return now })
	tinyCalls, searxCalls := 0, 0
	svc.SetProviderFactory(func(id, _ string) websearch.Provider {
		if id == "tinysearch" {
			var err error
			if tinyCalls == 0 {
				err = &websearch.ProviderError{Kind: websearch.ErrorQuota, Status: 429, RetryAfter: 10 * time.Second}
			}
			return chainHealthProvider{id: id, needsKey: true, err: err, calls: &tinyCalls}
		}
		return chainHealthProvider{id: id, calls: &searxCalls}
	})
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("first search: provider=%q err=%v", provider, err)
	}

	if err := secrets.Put(ctx, "ref-tiny", "key-rotated"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() != before {
		t.Fatal("key rotation changed the grant-binding chain hash")
	}
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "tinysearch" {
		t.Fatalf("new key was not tried: provider=%q err=%v", provider, err)
	}
	if tinyCalls != 2 || searxCalls != 1 {
		t.Fatalf("calls after rotation: tiny=%d searx=%d, want 2/1", tinyCalls, searxCalls)
	}
}

// A config change to one provider must not clear another provider's health.
func TestRefreshUnrelatedProviderConfigChangePreservesHealth(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := chainHealthFixture(t)
	counters := installChainHealthProviders(svc, authErrFor)
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("first search: provider=%q err=%v", provider, err)
	}

	row, err := store.GetWebSearchProvider(ctx, "searxng")
	if err != nil {
		t.Fatal(err)
	}
	row.BaseURL = "http://127.0.0.1:9999"
	if err := store.UpdateWebSearchProvider(ctx, row); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() == before {
		t.Fatal("unrelated config change did not change chain hash")
	}
	if provider, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err != nil || provider != "searxng" {
		t.Fatalf("search after config change: provider=%q err=%v", provider, err)
	}
	if *counters["tinysearch"] != 1 {
		t.Fatalf("unrelated config change reset sticky disable: calls=%d", *counters["tinysearch"])
	}
}

// Rotating one credential must leave every other provider's failure state alone.
func TestRefreshKeyRotationResetsOnlyRotatedProvider(t *testing.T) {
	ctx := context.Background()
	_, svc, secrets := chainHealthFixture(t)
	tinyCalls, searxCalls := 0, 0
	svc.SetProviderFactory(func(id, _ string) websearch.Provider {
		switch id {
		case "tinysearch":
			var err error
			if tinyCalls <= 1 {
				err = &websearch.ProviderError{Kind: websearch.ErrorAuth, Status: 401}
			}
			return chainHealthProvider{id: id, needsKey: true, err: err, calls: &tinyCalls}
		case "searxng":
			return chainHealthProvider{id: id,
				err: &websearch.ProviderError{Kind: websearch.ErrorAuth, Status: 401}, calls: &searxCalls}
		}
		return nil
	})
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before := svc.ChainHash()
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err == nil {
		t.Fatal("both providers failed, want an error")
	}
	if tinyCalls != 1 || searxCalls != 1 {
		t.Fatalf("calls before rotation: tiny=%d searx=%d, want 1/1", tinyCalls, searxCalls)
	}

	if err := secrets.Put(ctx, "ref-tiny", "key-rotated"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	if svc.ChainHash() != before {
		t.Fatal("key rotation changed the grant-binding chain hash")
	}
	if _, _, err := svc.Search(ctx, websearch.Query{Text: "x"}); err == nil {
		t.Fatal("both providers failed again, want an error")
	}
	if tinyCalls != 2 {
		t.Fatalf("rotated provider was not retried: calls=%d, want 2", tinyCalls)
	}
	if searxCalls != 1 {
		t.Fatalf("other provider's sticky disable was cleared: calls=%d, want 1", searxCalls)
	}
}
