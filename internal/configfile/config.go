// Package configfile loads an optional provider/model seed file. SQLite stays
// the source of truth for profiles; this file only creates missing ones.
package configfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
)

// EnvPath overrides the config file location.
const EnvPath = "SASMITA_CONFIG"

type File struct {
	Providers map[string]Provider `json:"providers"`
}

type Provider struct {
	Name      string  `json:"name"`
	Kind      string  `json:"kind"`
	BaseURL   string  `json:"baseUrl"`
	SecretRef string  `json:"secretRef"`
	APIKeyEnv string  `json:"apiKeyEnv"`
	APIKey    string  `json:"apiKey"`
	Models    []Model `json:"models"`
	// Auth picks the key header: "bearer", "x-api-key" or "api-key" (Azure).
	// Empty uses the kind's default.
	Auth string `json:"auth"`
	// Headers are extra, non-secret request headers.
	Headers map[string]string `json:"headers"`
}

type Model struct {
	ID             string `json:"id"`
	Name           string `json:"name"`
	ContextWindow  *int64 `json:"contextWindow"`
	SupportsTools  *bool  `json:"supportsTools"`
	SupportsVision *bool  `json:"supportsVision"` // images
	SupportsAudio  *bool  `json:"supportsAudio"`
	SupportsVideo  *bool  `json:"supportsVideo"`
	// LimitedSupport records an S3 failure: the model loses meta-tools and
	// visual-first. Config wins so a known-bad model is marked before a live run.
	LimitedSupport bool `json:"limitedSupport"`
}

// ResolvePath prefers an explicit env path, then a project-local
// .sasmita/config.json, then the app config directory.
func ResolvePath(configDir string) string {
	if env := strings.TrimSpace(os.Getenv(EnvPath)); env != "" {
		return env
	}
	local := filepath.Join(".sasmita", "config.json")
	if info, err := os.Stat(local); err == nil && !info.IsDir() {
		return local
	}
	return filepath.Join(configDir, "config.json")
}

// Load reads and validates a config file. A missing file is not an error.
func Load(path string) (*File, error) {
	if path == "" {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var file File
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("invalid config %s: %w", path, err)
	}
	for id, provider := range file.Providers {
		if strings.TrimSpace(id) == "" {
			return nil, fmt.Errorf("provider id is empty")
		}
		if strings.TrimSpace(provider.APIKey) != "" {
			return nil, fmt.Errorf("provider %s: raw apiKey is not allowed; use secretRef or apiKeyEnv", id)
		}
		if strings.TrimSpace(provider.Name) == "" {
			provider.Name = id
			file.Providers[id] = provider
		}
		if strings.TrimSpace(provider.Kind) == "" {
			provider.Kind = string(domain.ProviderOpenAICompatible)
			file.Providers[id] = provider
		}
		if !domain.ProviderKind(provider.Kind).Valid() {
			return nil, fmt.Errorf("provider %s: unknown kind %q", id, provider.Kind)
		}
		if strings.TrimSpace(provider.BaseURL) == "" {
			return nil, fmt.Errorf("provider %s: baseUrl is empty", id)
		}
		if !domain.AuthScheme(provider.Auth).Valid() {
			return nil, fmt.Errorf("provider %s: unknown auth %q; use bearer, x-api-key or api-key", id, provider.Auth)
		}
		if err := domain.ValidateProviderHeaders(provider.Headers); err != nil {
			return nil, fmt.Errorf("provider %s: %w", id, err)
		}
		if strings.TrimSpace(provider.SecretRef) == "" {
			provider.SecretRef = "sasmita-provider-" + id
			file.Providers[id] = provider
		}
	}
	return &file, nil
}

// Models returns configured model capabilities keyed by provider ID.
func (f *File) Models() map[string][]model.ModelInfo {
	out := make(map[string][]model.ModelInfo, len(f.Providers))
	for id, provider := range f.Providers {
		infos := make([]model.ModelInfo, 0, len(provider.Models))
		for _, spec := range provider.Models {
			if strings.TrimSpace(spec.ID) == "" {
				continue
			}
			infos = append(infos, model.ModelInfo{
				ID: spec.ID,
				Capabilities: model.ModelCapabilities{
					Tools:         model.BoolCapability(spec.SupportsTools),
					Vision:        model.BoolCapability(spec.SupportsVision),
					AudioInput:    model.BoolCapability(spec.SupportsAudio),
					VideoInput:    model.BoolCapability(spec.SupportsVideo),
					ContextWindow: spec.ContextWindow,
				},
				LimitedSupport: spec.LimitedSupport,
			})
		}
		if len(infos) > 0 {
			out[id] = infos
		}
	}
	return out
}

// Seed creates missing profiles and, when requested, copies an environment
// key into the OS credential store. Existing profiles are never overwritten.
func Seed(ctx context.Context, file *File, store *repositories.Store, keyStore secrets.Store, now func() time.Time) error {
	if file == nil {
		return nil
	}
	ids := make([]string, 0, len(file.Providers))
	for id := range file.Providers {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		provider := file.Providers[id]
		if provider.APIKeyEnv != "" {
			if key := os.Getenv(provider.APIKeyEnv); key != "" {
				if err := keyStore.Put(ctx, provider.SecretRef, key); err != nil {
					return fmt.Errorf("provider %s: store credential: %w", id, err)
				}
			}
		}
		_, err := store.GetProviderProfile(ctx, id)
		if err == nil {
			continue
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return fmt.Errorf("provider %s: %w", id, err)
		}
		stamp := now()
		profile := &domain.ProviderProfile{
			ID:          id,
			Kind:        domain.ProviderKind(provider.Kind),
			DisplayName: provider.Name,
			BaseURL:     strings.TrimSpace(provider.BaseURL),
			SecretRef:   provider.SecretRef,
			Auth:        domain.AuthScheme(provider.Auth),
			Headers:     provider.Headers,
			CreatedAt:   stamp,
			UpdatedAt:   stamp,
		}
		if err := store.CreateProviderProfile(ctx, profile); err != nil {
			return fmt.Errorf("provider %s: %w", id, err)
		}
	}
	return nil
}
