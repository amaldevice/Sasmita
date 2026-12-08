// Package configfile loads an optional provider/model seed file. SQLite stays
// the source of truth for profiles; this file only creates missing ones.
package configfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
	"github.com/amaldevice/sasmita/internal/websearch"
)

// EnvPath overrides the config file location.
const EnvPath = "SASMITA_CONFIG"

type File struct {
	Providers  map[string]Provider  `json:"providers"`
	MCPServers map[string]MCPServer `json:"mcpServers"`
	WebSearch  *WebSearchFile       `json:"websearch"`
}

// WebSearchFile seeds the ordered provider chain for the websearch tool.
type WebSearchFile struct {
	Providers []WebSearchProvider `json:"providers"`
}

type WebSearchProvider struct {
	ID        string `json:"id"`
	Enabled   *bool  `json:"enabled"`
	SecretRef string `json:"secretRef"`
	APIKeyEnv string `json:"apiKeyEnv"`
	BaseURL   string `json:"baseUrl"`
	// APIKey exists only so Load can reject it with a clear message.
	APIKey string `json:"apiKey"`
}

var webSearchIDs = map[string]bool{
	"tinysearch": true, "tavily": true, "exa": true, "parallel": true,
	"firecrawl": true, "searxng": true, "exa-mcp": true,
}

// MCPServer seeds a server the same way Provider seeds a profile: values are
// named, never embedded. tokenEnv/envNames point at environment variables whose
// values are copied into the Keychain; headers may hold only non-secret values
// because credential headers are refused just as they are for providers.
type MCPServer struct {
	Name       string            `json:"name"`
	Transport  string            `json:"transport"`
	URL        string            `json:"url"`
	Command    string            `json:"command"`
	Args       []string          `json:"args"`
	SecretRef  string            `json:"secretRef"`
	TokenEnv   string            `json:"tokenEnv"`
	HeaderName string            `json:"headerName"`
	EnvNames   []string          `json:"envNames"`
	Headers    map[string]string `json:"headers"`
	// Raw credential fields exist only so Load can reject them with a clear
	// message. Their values are never seeded.
	Token  string `json:"token"`
	APIKey string `json:"apiKey"`
	Secret string `json:"secret"`
}

const (
	defaultMCPStartupTimeout = 10 * time.Second
	defaultMCPCallTimeout    = 30 * time.Second
	defaultMCPIdleTimeout    = 60 * time.Second
	defaultMCPConcurrency    = 2
	defaultMCPProfile        = "read_only"
	defaultMCPHeader         = "Authorization"
)

var mcpHeaderName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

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
	// ACPAdapter names a registered Omniflow-ACP adapter; ACPCommand is an
	// explicit executable wrapped as a generic acp-stdio adapter; ACPModel is
	// the optional default model for kind "acp".
	ACPAdapter string `json:"acpAdapter"`
	ACPCommand string `json:"acpCommand"`
	ACPModel   string `json:"acpModel"`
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
		if domain.ProviderKind(provider.Kind) == domain.ProviderACP {
			if strings.TrimSpace(provider.BaseURL) != "" {
				return nil, fmt.Errorf("provider %s: baseUrl must be empty for kind acp", id)
			}
			if strings.TrimSpace(provider.ACPAdapter) == "" && strings.TrimSpace(provider.ACPCommand) == "" {
				return nil, fmt.Errorf("provider %s: acpAdapter or acpCommand is required for kind acp", id)
			}
		} else if strings.TrimSpace(provider.BaseURL) == "" {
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
	for id, server := range file.MCPServers {
		if err := validateMCPServer(id, &server); err != nil {
			return nil, err
		}
		file.MCPServers[id] = server
	}
	if file.WebSearch != nil {
		validateWebSearch(file.WebSearch)
	}
	return &file, nil
}

// validateWebSearch normalizes the ordered chain and enforces the no-raw-secret
// rule. Unknown provider ids are skipped with a warning: a newer build's id
// must not stop startup on an older config file.
func validateWebSearch(ws *WebSearchFile) {
	out := ws.Providers[:0]
	for _, p := range ws.Providers {
		if !webSearchIDs[p.ID] {
			log.Printf("websearch provider %q is unknown; skipped", p.ID)
			continue
		}
		if strings.TrimSpace(p.APIKey) != "" {
			log.Printf("websearch provider %s: raw apiKey is not allowed; skipped", p.ID)
			continue
		}
		p.ID = strings.TrimSpace(p.ID)
		if strings.TrimSpace(p.SecretRef) == "" {
			ref := "sasmita-websearch-" + p.ID
			p.SecretRef = ref
		}
		p.BaseURL = strings.TrimSpace(p.BaseURL)
		if p.ID == "searxng" && !websearch.ValidateBaseURL(p.BaseURL) {
			log.Printf("websearch provider searxng: baseUrl must be an http(s) URL; skipped")
			continue
		}
		out = append(out, p)
	}
	ws.Providers = out
}

// SeedWebSearch creates missing chain rows. Env keys are copied only when the
// credential store has no value for the reference; existing rows are untouched.
func SeedWebSearch(ctx context.Context, file *File, store *repositories.Store, keyStore secrets.Store, now func() time.Time) error {
	if file == nil || file.WebSearch == nil {
		return nil
	}
	for position, cfg := range file.WebSearch.Providers {
		if cfg.APIKeyEnv != "" {
			if key := os.Getenv(cfg.APIKeyEnv); key != "" {
				if _, err := keyStore.Get(ctx, cfg.SecretRef); errors.Is(err, secrets.ErrNotFound) {
					if err := keyStore.Put(ctx, cfg.SecretRef, key); err != nil {
						return fmt.Errorf("websearch provider %s: store credential: %w", cfg.ID, err)
					}
				} else if err != nil {
					return fmt.Errorf("websearch provider %s: read credential: %w", cfg.ID, err)
				}
			}
		}
		if _, err := store.GetWebSearchProvider(ctx, cfg.ID); err == nil {
			continue
		} else if !errors.Is(err, domain.ErrWebSearchProviderNotFound) {
			return fmt.Errorf("websearch provider %s: %w", cfg.ID, err)
		}
		enabled := true
		if cfg.Enabled != nil {
			enabled = *cfg.Enabled
		}
		stamp := now()
		row := &domain.WebSearchProvider{
			ID: cfg.ID, Position: position, Enabled: enabled,
			SecretRef: cfg.SecretRef, APIKeyEnv: cfg.APIKeyEnv, BaseURL: cfg.BaseURL,
			CreatedAt: stamp, UpdatedAt: stamp,
		}
		if err := store.CreateWebSearchProvider(ctx, row); err != nil {
			return fmt.Errorf("websearch provider %s: %w", cfg.ID, err)
		}
	}
	return nil
}

// validateMCPServer normalizes defaults and enforces the no-raw-secret rule.
// A server is either a STDIO command or an HTTP endpoint, never both.
func validateMCPServer(id string, server *MCPServer) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("mcp server id is empty")
	}
	if strings.TrimSpace(server.Token) != "" || strings.TrimSpace(server.APIKey) != "" || strings.TrimSpace(server.Secret) != "" {
		return fmt.Errorf("mcp server %s: raw secret is not allowed; use tokenEnv or envNames", id)
	}
	if err := domain.ValidateProviderHeaders(server.Headers); err != nil {
		return fmt.Errorf("mcp server %s: %w", id, err)
	}
	server.URL, server.Command = strings.TrimSpace(server.URL), strings.TrimSpace(server.Command)
	transport := strings.TrimSpace(server.Transport)
	if transport == "" {
		if server.Command == "" && server.URL != "" {
			transport = string(domain.MCPTransportHTTP)
		} else {
			transport = string(domain.MCPTransportStdio)
		}
	}
	if !domain.MCPTransport(transport).Valid() {
		return fmt.Errorf("mcp server %s: unknown transport %q; use stdio or http", id, transport)
	}
	server.Transport = transport
	switch domain.MCPTransport(transport) {
	case domain.MCPTransportHTTP:
		if server.Command != "" {
			return fmt.Errorf("mcp server %s: http transport cannot have a command", id)
		}
		if !validMCPEndpoint(server.URL) {
			return fmt.Errorf("mcp server %s: url must be an http(s) URL", id)
		}
		server.Args = nil
	case domain.MCPTransportStdio:
		if server.URL != "" {
			return fmt.Errorf("mcp server %s: stdio transport cannot have a url", id)
		}
		if server.Command == "" {
			return fmt.Errorf("mcp server %s: command is empty", id)
		}
	}
	if strings.TrimSpace(server.Name) == "" {
		server.Name = id
	}
	if strings.TrimSpace(server.HeaderName) == "" {
		server.HeaderName = defaultMCPHeader
	}
	if !mcpHeaderName.MatchString(server.HeaderName) {
		return fmt.Errorf("mcp server %s: invalid headerName %q", id, server.HeaderName)
	}
	if strings.TrimSpace(server.SecretRef) == "" {
		server.SecretRef = "sasmita-mcp-" + id
	}
	return nil
}

func validMCPEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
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
			ACPAdapter:  strings.TrimSpace(provider.ACPAdapter),
			ACPCommand:  strings.TrimSpace(provider.ACPCommand),
			ACPModel:    strings.TrimSpace(provider.ACPModel),
			CreatedAt:   stamp,
			UpdatedAt:   stamp,
		}
		if err := store.CreateProviderProfile(ctx, profile); err != nil {
			return fmt.Errorf("provider %s: %w", id, err)
		}
	}
	mcpIDs := make([]string, 0, len(file.MCPServers))
	for id := range file.MCPServers {
		mcpIDs = append(mcpIDs, id)
	}
	sort.Strings(mcpIDs)
	for _, id := range mcpIDs {
		cfg := file.MCPServers[id]
		env, headers := mcpSecretValues(cfg)
		if len(env) > 0 || len(headers) > 0 {
			if err := keyStore.Put(ctx, cfg.SecretRef, repositories.EncodeMCPSecret(env, headers)); err != nil {
				return fmt.Errorf("mcp server %s: store credential: %w", id, err)
			}
		}
		// Seeded servers start disabled and never overwrite one the user has
		// edited or enabled in Settings.
		_, err := store.GetMCPServer(ctx, id)
		if err == nil {
			continue
		}
		if !errors.Is(err, domain.ErrMCPNotFound) {
			return fmt.Errorf("mcp server %s: %w", id, err)
		}
		stamp := now()
		server := &domain.MCPServer{
			ID: id, Name: cfg.Name, Transport: domain.MCPTransport(cfg.Transport),
			URL: cfg.URL, Command: cfg.Command, Args: append([]string(nil), cfg.Args...),
			EnvNames: sortedSecretNames(env), HeaderNames: sortedSecretNames(headers),
			SecretRef: cfg.SecretRef, Enabled: false,
			StartupTimeout:    defaultMCPStartupTimeout,
			CallTimeout:       defaultMCPCallTimeout,
			IdleTimeout:       defaultMCPIdleTimeout,
			Concurrency:       defaultMCPConcurrency,
			PermissionProfile: defaultMCPProfile,
			CreatedAt:         stamp, UpdatedAt: stamp,
		}
		if err := store.CreateMCPServer(ctx, server); err != nil {
			return fmt.Errorf("mcp server %s: %w", id, err)
		}
	}
	return nil
}

// mcpSecretValues builds the Keychain envelope from named environment values
// and non-secret config headers. Nothing here is written to SQLite.
func mcpSecretValues(cfg MCPServer) (map[string]string, map[string]string) {
	env := make(map[string]string)
	headers := make(map[string]string)
	for name, value := range cfg.Headers {
		headers[name] = value
	}
	transport := cfg.Transport
	if transport == "" {
		transport = string(domain.MCPTransportStdio)
	}
	headerName := cfg.HeaderName
	if headerName == "" {
		headerName = defaultMCPHeader
	}
	if token := strings.TrimSpace(cfg.TokenEnv); token != "" {
		if value := os.Getenv(token); value != "" {
			if transport == string(domain.MCPTransportHTTP) {
				headers[headerName] = value
			} else {
				env[token] = value
			}
		}
	}
	if transport == string(domain.MCPTransportStdio) {
		for _, name := range cfg.EnvNames {
			if value := os.Getenv(name); value != "" {
				env[name] = value
			}
		}
	}
	return env, headers
}

func sortedSecretNames(values map[string]string) []string {
	out := make([]string, 0, len(values))
	for name := range values {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}
