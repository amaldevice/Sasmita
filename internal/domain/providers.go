package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ProviderKind selects the wire format an adapter speaks. Each profile carries
// its own base URL; credentials live in the OS keychain (TAD §13.3, §15.6).
// Kind "acp" names an external ACP agent (Omniflow-ACP) instead of an HTTP
// endpoint: it carries an adapter name or custom command plus an optional
// model, with no base URL or API key.
type ProviderKind string

const (
	ProviderOpenAICompatible    ProviderKind = "openai-compatible"
	ProviderAnthropicCompatible ProviderKind = "anthropic-compatible"
	ProviderACP                 ProviderKind = "acp"
)

func (k ProviderKind) Valid() bool {
	return k == ProviderOpenAICompatible || k == ProviderAnthropicCompatible || k == ProviderACP
}

// IsACP is the single typed check for the acp kind (finding 12): callers
// compare kinds through it instead of scattering the "acp" literal.
func (k ProviderKind) IsACP() bool { return k == ProviderACP }

// AuthScheme names the header that carries a profile's API key. Empty means
// the kind's default: Bearer for OpenAI-compatible, x-api-key for
// Anthropic-compatible. Values match model.Auth*.
type AuthScheme string

const (
	AuthDefault AuthScheme = ""
	AuthBearer  AuthScheme = "bearer"
	AuthXAPIKey AuthScheme = "x-api-key"
	AuthAPIKey  AuthScheme = "api-key"
)

func (a AuthScheme) Valid() bool {
	switch a {
	case AuthDefault, AuthBearer, AuthXAPIKey, AuthAPIKey:
		return true
	}
	return false
}

// MaxProviderHeaders bounds how many extra headers a profile may carry.
const MaxProviderHeaders = 16

var headerName = regexp.MustCompile("^[!#$%&'*+.^_`|~0-9A-Za-z-]+$")

// reservedHeaders are set by Sasmita itself. Credential headers are refused
// because extra headers are stored in plain SQLite; a key belongs in the
// Keychain and reaches the wire through AuthScheme.
var reservedHeaders = map[string]bool{
	"authorization": true, "proxy-authorization": true, "x-api-key": true, "api-key": true,
	"cookie": true, "content-type": true, "content-length": true, "host": true,
}

// ValidateProviderHeaders checks a profile's extra, non-secret request headers.
func ValidateProviderHeaders(headers map[string]string) error {
	if len(headers) > MaxProviderHeaders {
		return fmt.Errorf("%w: at most %d extra headers", ErrInvalidArgument, MaxProviderHeaders)
	}
	for name, value := range headers {
		if !headerName.MatchString(name) {
			return fmt.Errorf("%w: header name %q is not valid", ErrInvalidArgument, name)
		}
		if reservedHeaders[strings.ToLower(name)] {
			return fmt.Errorf("%w: header %s is set by Sasmita; put API keys in the key field", ErrInvalidArgument, name)
		}
		if strings.ContainsAny(value, "\r\n") || len(value) > 1024 {
			return fmt.Errorf("%w: header %s has an invalid value", ErrInvalidArgument, name)
		}
	}
	return nil
}

// ProviderProfile is safe to persist and display: SecretRef is an opaque
// keychain reference, never a raw API key.
type ProviderProfile struct {
	ID          string
	Kind        ProviderKind
	DisplayName string
	BaseURL     string
	SecretRef   string
	// Auth and Headers shape the request; neither holds a credential.
	Auth       AuthScheme
	Headers    map[string]string
	ACPAdapter string
	ACPCommand string
	ACPModel   string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// AddProviderProfileRequest is the typed command for adding a profile. The key
// is accepted here only to be handed straight to the secret store; it may be
// empty for a local server.
type AddProviderProfileRequest struct {
	Kind        ProviderKind      `json:"kind"`
	DisplayName string            `json:"displayName"`
	BaseURL     string            `json:"baseUrl"`
	APIKey      string            `json:"apiKey"`
	Auth        AuthScheme        `json:"auth"`
	Headers     map[string]string `json:"headers"`
	ACPAdapter  string            `json:"acpAdapter"`
	ACPCommand  string            `json:"acpCommand"`
	ACPModel    string            `json:"acpModel"`
}

// UpdateProviderProfileRequest carries an empty APIKey when the credential is
// unchanged. A nil Auth or Headers keeps the stored value; an empty map clears
// the headers.
type UpdateProviderProfileRequest struct {
	ID          string            `json:"id"`
	Kind        ProviderKind      `json:"kind"`
	DisplayName string            `json:"displayName"`
	BaseURL     string            `json:"baseUrl"`
	APIKey      string            `json:"apiKey"`
	Auth        *AuthScheme       `json:"auth"`
	Headers     map[string]string `json:"headers"`
	ACPAdapter  string            `json:"acpAdapter"`
	ACPCommand  string            `json:"acpCommand"`
	ACPModel    string            `json:"acpModel"`
}

// ConnectionResult is a plain-language outcome for Test connection. Code is a
// stable machine-readable reason the UI localizes; Message stays the fallback
// plain-language text for callers that do not localize.
type ConnectionResult struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// Connection result codes surfaced to the settings UI.
const (
	ConnectionOK            = "ok"
	ConnectionUnauthorized  = "unauthorized"
	ConnectionUnreachable   = "unreachable"
	ConnectionACPMissingBin = "acp_binary_missing"
	ConnectionACPNotReady   = "acp_not_ready"
	ConnectionACPUnknown    = "acp_unknown_adapter"
	ConnectionError         = "error"
)

// ACPAgentCatalogEntry describes one connectable ACP agent: its registry
// name, the binary Sasmita would run, and whether that binary is installed
// on this machine. Subscription agents authenticate inside their own binary
// (the user's own login); Sasmita never sees or stores those credentials.
type ACPAgentCatalogEntry struct {
	Name        string `json:"name"`
	DisplayName string `json:"displayName"`
	Binary      string `json:"binary"`
	Transport   string `json:"transport"` // "acp-stdio" or "cli"
	Installed   bool   `json:"installed"`
	Path        string `json:"path,omitempty"`
	// InstallCommand/SignInCommand are fixed official commands the guided
	// terminal wizard may run for this agent; empty means no guided action
	// (DocsURL is the fallback). Sign-in always happens inside the agent's
	// own binary and browser flow — Sasmita never handles credentials.
	InstallCommand string `json:"installCommand,omitempty"`
	SignInCommand  string `json:"signInCommand,omitempty"`
	DocsURL        string `json:"docsURL,omitempty"`
}
