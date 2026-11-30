package domain

import (
	"errors"
	"time"
)

// WebSearchProvider is one ordered entry in the provider chain. It holds only
// references and names: no credential value ever reaches SQLite (ADR-0006).
type WebSearchProvider struct {
	ID        string
	Position  int
	Enabled   bool
	SecretRef string
	APIKeyEnv string
	BaseURL   string
	CreatedAt time.Time
	UpdatedAt time.Time
}

var ErrWebSearchProviderNotFound = errors.New("web search provider not found")
