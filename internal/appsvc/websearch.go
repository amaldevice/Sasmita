package appsvc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"strings"
	"sync"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/usage"
	"github.com/amaldevice/sasmita/internal/websearch"
)

// WebSearchService builds the Provider chain from persisted rows and resolves
// credentials from the secret port at refresh time. No key is ever stored in
// SQLite or exposed through a DTO.
type WebSearchService struct {
	store   *repositories.Store
	secrets secrets.Store
	// providerFactory is injectable so integration tests can use fake adapters
	// without network access.
	providerFactory func(id, baseURL string) websearch.Provider
	mu              sync.RWMutex
	chain           *websearch.Chain
	hash            string
}

func NewWebSearchService(store *repositories.Store, keyStore secrets.Store) *WebSearchService {
	return &WebSearchService{store: store, secrets: keyStore}
}

// SetProviderFactory replaces adapter construction with a fake for tests.
func (s *WebSearchService) SetProviderFactory(fn func(id, baseURL string) websearch.Provider) {
	s.providerFactory = fn
}

func (s *WebSearchService) newProvider(id, baseURL string) websearch.Provider {
	if s.providerFactory != nil {
		return s.providerFactory(id, baseURL)
	}
	return providerForWebSearchID(id, baseURL)
}

func providerForWebSearchID(id, baseURL string) websearch.Provider {
	switch id {
	case "tinysearch":
		return websearch.TinySearch()
	case "tavily":
		return websearch.Tavily()
	case "exa":
		return websearch.Exa()
	case "parallel":
		return websearch.Parallel()
	case "firecrawl":
		return websearch.Firecrawl()
	case "searxng":
		return websearch.SearXNG(baseURL)
	case "exa-mcp":
		return websearch.ExaMCP()
	default:
		return nil
	}
}

// Refresh rebuilds the chain from the current SQLite rows.
func (s *WebSearchService) Refresh(ctx context.Context) error {
	rows, err := s.store.ListWebSearchProviders(ctx)
	if err != nil {
		return err
	}
	providers := make([]websearch.Provider, 0, len(rows))
	keys := make(map[string]string, len(rows))
	enabled := make(map[string]bool, len(rows))
	var digest strings.Builder
	for _, row := range rows {
		p := s.newProvider(row.ID, row.BaseURL)
		if p == nil {
			continue
		}
		providers = append(providers, p)
		enabled[row.ID] = row.Enabled
		keys[row.ID] = s.resolveKey(ctx, row, p)
		digest.WriteString(row.ID + ":" + boolText(row.Enabled) + ":" + row.SecretRef + ":" + row.BaseURL + ";")
	}
	sum := sha256.Sum256([]byte(digest.String()))
	hash := hex.EncodeToString(sum[:])
	chain := websearch.New(providers, keys, enabled)
	s.mu.Lock()
	s.chain, s.hash = chain, hash
	s.mu.Unlock()
	return nil
}

func boolText(v bool) string {
	if v {
		return "1"
	}
	return "0"
}

func (s *WebSearchService) resolveKey(ctx context.Context, row domain.WebSearchProvider, p websearch.Provider) string {
	if !p.NeedsKey() {
		return ""
	}
	if strings.TrimSpace(row.SecretRef) != "" && s.secrets != nil {
		key, err := s.secrets.Get(ctx, row.SecretRef)
		if err == nil && strings.TrimSpace(key) != "" {
			return key
		}
		if err != nil && !errors.Is(err, secrets.ErrNotFound) {
			return ""
		}
	}
	if strings.TrimSpace(row.APIKeyEnv) != "" {
		return os.Getenv(row.APIKeyEnv)
	}
	return ""
}

// Test runs one small query against a single provider, without touching the
// live chain or its cooldown state.
func (s *WebSearchService) Test(ctx context.Context, id string) error {
	row, err := s.store.GetWebSearchProvider(ctx, id)
	if err != nil {
		return err
	}
	p := s.newProvider(row.ID, row.BaseURL)
	if p == nil {
		return domain.ErrWebSearchProviderNotFound
	}
	keys := map[string]string{id: s.resolveKey(ctx, *row, p)}
	chain := websearch.New([]websearch.Provider{p}, keys, map[string]bool{id: true})
	_, _, err = chain.Search(ctx, websearch.Query{Text: "sasmita connection test", NumResults: 1})
	return err
}

// ChainHash identifies the current chain for approval-grant invalidation.
func (s *WebSearchService) ChainHash() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.hash
}

// Search implements tools.WebSearchService.
func (s *WebSearchService) Search(ctx context.Context, q websearch.Query) (string, []websearch.Result, error) {
	s.mu.RLock()
	chain := s.chain
	s.mu.RUnlock()
	if chain == nil {
		return "", nil, &websearch.Error{Kind: websearch.ErrorConfig, Message: "no web search provider configured; check Settings"}
	}
	return chain.Search(ctx, q)
}

// RecordWebSearch implements tools.WebSearchUsageRecorder. Only counts and the
// typed outcome are persisted; query text never leaves the tool boundary.
func (s *WebSearchService) RecordWebSearch(ctx context.Context, runID string, usageRecord tools.WebSearchUsage) error {
	if runID == "" || s.store == nil {
		return nil
	}
	egress := ""
	if usageRecord.ProviderID != "" {
		row, err := s.store.GetWebSearchProvider(ctx, usageRecord.ProviderID)
		if err == nil {
			egress = websearch.EgressFor(row.BaseURL)
		}
	}
	return s.store.AddWebSearchUsage(ctx, usage.WebSearchRecord{
		RunID: runID, ProviderID: usageRecord.ProviderID, Egress: egress,
		Results: int64(usageRecord.Results), Outcome: usageRecord.Outcome,
	})
}
