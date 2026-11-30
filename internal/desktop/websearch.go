package desktop

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
	"github.com/amaldevice/sasmita/internal/websearch"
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

func webSearchEnvFor(id string) string { return websearch.EnvFor(id) }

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
		if !websearch.ValidateBaseURL(*req.BaseURL) {
			return WebSearchProviderDTO{}, errors.New("baseUrl must be an https URL or http loopback without credentials, query or fragment")
		}
		row.BaseURL = strings.TrimSpace(*req.BaseURL)
	}
	if strings.TrimSpace(req.APIKey) != "" && row.SecretRef != "" {
		if err := s.webSearchSecrets.Put(ctx, row.SecretRef, req.APIKey); err != nil {
			return WebSearchProviderDTO{}, err
		}
	}
	row.UpdatedAt = time.Now()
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
		row.UpdatedAt = time.Now()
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

// AdoptWebSearchEnv stores a detected environment key in the OS credential
// store so the provider becomes usable after one explicit click.
func (s *Service) AdoptWebSearchEnv(ctx context.Context, id string) (WebSearchProviderDTO, error) {
	if err := s.webSearchReady(); err != nil {
		return WebSearchProviderDTO{}, err
	}
	row, err := s.webSearchStore.GetWebSearchProvider(ctx, id)
	if err != nil {
		return WebSearchProviderDTO{}, err
	}
	env := row.APIKeyEnv
	if env == "" {
		env = websearch.EnvFor(id)
	}
	key := os.Getenv(env)
	if strings.TrimSpace(key) == "" {
		return WebSearchProviderDTO{}, errors.New("environment variable is not set: " + env)
	}
	if err := s.webSearchSecrets.Put(ctx, row.SecretRef, key); err != nil {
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

// DetectSearXNG probes the common loopback endpoint. A detected instance is
// still "detected, not tested" until the user runs Test.
func (s *Service) DetectSearXNG(ctx context.Context) (bool, error) {
	probeCtx, cancel := context.WithTimeout(ctx, 700*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodGet,
		"http://127.0.0.1:8888/search?q=sasmita&format=json", nil)
	if err != nil {
		return false, err
	}
	client := &http.Client{Timeout: 700 * time.Millisecond, Transport: &http.Transport{Proxy: nil}}
	resp, err := client.Do(req)
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK, nil
}
