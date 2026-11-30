package desktop

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
)

type WebSearchProviderDTO struct {
	ID          string `json:"id"`
	Position    int    `json:"position"`
	Enabled     bool   `json:"enabled"`
	SecretRef   string `json:"secretRef"`
	APIKeyEnv   string `json:"apiKeyEnv"`
	BaseURL     string `json:"baseUrl"`
	HasKey      bool   `json:"hasKey"`
	DetectedEnv bool   `json:"detectedEnv"`
	Keyless     bool   `json:"keyless"`
	Egress      string `json:"egress"`
}

type UpdateWebSearchProviderRequestDTO struct {
	Enabled  *bool   `json:"enabled,omitempty"`
	Position *int    `json:"position,omitempty"`
	BaseURL  *string `json:"baseUrl,omitempty"`
	APIKey   string  `json:"apiKey,omitempty"`
}

func (s *Service) SetWebSearch(service *appsvc.WebSearchService, store *repositories.Store, keyStore secrets.Store) {
	s.webSearch = service
	s.webSearchStore = store
	s.webSearchSecrets = keyStore
}

func webSearchEnvFor(id string) string {
	return map[string]string{
		"tinysearch": "TINYFISH_API_KEY", "tavily": "TAVILY_API_KEY",
		"exa": "EXA_API_KEY", "parallel": "PARALLEL_API_KEY", "firecrawl": "FIRECRAWL_API_KEY",
	}[id]
}

func webSearchEgress(row domain.WebSearchProvider) string {
	if row.ID == "searxng" {
		u, err := url.Parse(strings.TrimSpace(row.BaseURL))
		if err == nil {
			switch strings.ToLower(u.Hostname()) {
			case "localhost", "127.0.0.1", "::1":
				return "local"
			}
		}
	}
	return "remote"
}

func (s *Service) webSearchReady() error {
	if s.webSearch == nil || s.webSearchStore == nil || s.webSearchSecrets == nil {
		return errors.New("web search is not configured")
	}
	return nil
}

func (s *Service) ListWebSearchProviders(ctx context.Context) ([]WebSearchProviderDTO, error) {
	if err := s.webSearchReady(); err != nil {
		return nil, err
	}
	rows, err := s.webSearchStore.ListWebSearchProviders(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]WebSearchProviderDTO, 0, len(rows))
	for _, row := range rows {
		dto := WebSearchProviderDTO{
			ID: row.ID, Position: row.Position, Enabled: row.Enabled,
			SecretRef: row.SecretRef, APIKeyEnv: row.APIKeyEnv, BaseURL: row.BaseURL,
			Keyless: row.ID == "searxng" || row.ID == "exa-mcp", Egress: webSearchEgress(row),
		}
		if row.SecretRef != "" {
			if key, err := s.webSearchSecrets.Get(ctx, row.SecretRef); err == nil && strings.TrimSpace(key) != "" {
				dto.HasKey = true
			}
		}
		env := row.APIKeyEnv
		if env == "" {
			env = webSearchEnvFor(row.ID)
		}
		if env != "" && strings.TrimSpace(os.Getenv(env)) != "" {
			dto.DetectedEnv = true
		}
		out = append(out, dto)
	}
	return out, nil
}

func (s *Service) UpdateWebSearchProvider(ctx context.Context, id string, req UpdateWebSearchProviderRequestDTO) (WebSearchProviderDTO, error) {
	if err := s.webSearchReady(); err != nil {
		return WebSearchProviderDTO{}, err
	}
	row, err := s.webSearchStore.GetWebSearchProvider(ctx, id)
	if err != nil {
		return WebSearchProviderDTO{}, err
	}
	if req.Enabled != nil {
		row.Enabled = *req.Enabled
	}
	if req.Position != nil {
		row.Position = *req.Position
	}
	if req.BaseURL != nil {
		row.BaseURL = strings.TrimSpace(*req.BaseURL)
	}
	if strings.TrimSpace(req.APIKey) != "" && row.SecretRef != "" {
		if err := s.webSearchSecrets.Put(ctx, row.SecretRef, req.APIKey); err != nil {
			return WebSearchProviderDTO{}, err
		}
	}
	row.UpdatedAt = s.webSearch.Now()
	if err := s.webSearchStore.UpdateWebSearchProvider(ctx, row); err != nil {
		return WebSearchProviderDTO{}, err
	}
	if err := s.webSearch.Refresh(ctx); err != nil {
		return WebSearchProviderDTO{}, err
	}
	rows, err := s.ListWebSearchProviders(ctx)
	if err != nil {
		return WebSearchProviderDTO{}, err
	}
	for _, dto := range rows {
		if dto.ID == id {
			return dto, nil
		}
	}
	return WebSearchProviderDTO{}, domain.ErrWebSearchProviderNotFound
}

func (s *Service) SetWebSearchEnabled(ctx context.Context, enabled bool) error {
	if err := s.webSearchReady(); err != nil {
		return err
	}
	rows, err := s.webSearchStore.ListWebSearchProviders(ctx)
	if err != nil {
		return err
	}
	for _, row := range rows {
		row.Enabled = enabled
		row.UpdatedAt = s.webSearch.Now()
		if err := s.webSearchStore.UpdateWebSearchProvider(ctx, &row); err != nil {
			return err
		}
	}
	return s.webSearch.Refresh(ctx)
}

func (s *Service) TestWebSearchProvider(ctx context.Context, id string) (ConnectionResultDTO, error) {
	if err := s.webSearchReady(); err != nil {
		return ConnectionResultDTO{}, err
	}
	err := s.webSearch.Test(ctx, id)
	if err != nil {
		return ConnectionResultDTO{OK: false, Message: err.Error()}, nil
	}
	return ConnectionResultDTO{OK: true, Message: "Connected."}, nil
}
