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
	"github.com/amaldevice/sasmita/internal/websearch"
)

var webSearchGlobalEnv = map[string]string{
	"tinysearch": "TINYFISH_API_KEY",
	"tavily":     "TAVILY_API_KEY",
	"exa":        "EXA_API_KEY",
	"parallel":   "PARALLEL_API_KEY",
	"firecrawl":  "FIRECRAWL_API_KEY",
}

// WebSearchService builds the Provider chain from persisted rows and resolves
// credentials from the secret port at refresh time. No key is ever stored in
// SQLite or exposed through a DTO.
type WebSearchService struct {
	store   *repositories.Store
	secrets secrets.Store
	mu      sync.RWMutex
	chain   *websearch.Chain
	hash    string
}

func NewWebSearchService(store *repositories.Store, keyStore secrets.Store) *WebSearchService {
	return &WebSearchService{store: store, secrets: keyStore}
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
		p := providerForWebSearchID(row.ID, row.BaseURL)
		if p == nil {
			continue
		}
		providers = append(providers, p)
		enabled[row.ID] = row.Enabled
		keys[row.ID] = s.resolveKey(ctx, row, p)
		digest.WriteString(row.ID + ":" + boolText(row.Enabled) + ":" + row.SecretRef + ";")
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
		if key := os.Getenv(row.APIKeyEnv); strings.TrimSpace(key) != "" {
			return key
		}
	}
	if env := webSearchGlobalEnv[row.ID]; env != "" {
		return os.Getenv(env)
	}
	return ""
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
