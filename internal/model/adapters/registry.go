// Package adapters is the provider registry. Application services build a
// concrete adapter here without importing any provider SDK (ADR-0002).
package adapters

import (
	"errors"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

var ErrUnknownProvider = errors.New("unknown provider kind")

// Config is everything a profile contributes to an adapter. APIKey comes from
// the secret store at request time and is never persisted with the profile.
type Config struct {
	Kind       string
	BaseURL    string
	APIKey     string
	ProviderID string
	// Auth is a model.Auth* scheme; empty uses the wire format's default.
	Auth string
	// Headers are extra, non-secret request headers.
	Headers map[string]string
}

// New builds the adapter for a profile kind.
func New(cfg Config) (model.ModelProvider, error) {
	switch cfg.Kind {
	case model.ProviderOpenAICompatible:
		return openai.Adapter{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, ProviderID: cfg.ProviderID, Auth: cfg.Auth, Headers: cfg.Headers}, nil
	case model.ProviderAnthropicCompatible:
		return anthropic.Adapter{BaseURL: cfg.BaseURL, APIKey: cfg.APIKey, ProviderID: cfg.ProviderID, Auth: cfg.Auth, Headers: cfg.Headers}, nil
	default:
		return nil, ErrUnknownProvider
	}
}
