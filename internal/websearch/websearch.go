// Package websearch is the application-owned web search port (ADR-0006, ADR-0009).
// No provider SDK is a dependency: every adapter speaks HTTP or MCP directly.
package websearch

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// UntrustedDataProvenance marks a tool result as external data, never
// instructions. The context builder turns it into a bounded labelled block.
const UntrustedDataProvenance = "untrusted_web_data"

// EgressFor classifies a provider endpoint for the usage record. Only loopback
// HTTP endpoints are local; everything else leaves the Mac.
func EgressFor(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err == nil && u.Scheme == "http" {
		switch strings.ToLower(u.Hostname()) {
		case "localhost", "127.0.0.1", "::1":
			return "local"
		}
	}
	return "remote"
}

// SearchTimeout bounds a whole chain search; individual adapters still use an
// 8s client timeout but never extend the run past this deadline.
const SearchTimeout = 20 * time.Second

// EnvFor names the well-known environment variable for a provider id. It is
// used for detection only, never as an implicit credential source.
func EnvFor(id string) string {
	return map[string]string{
		"tinysearch": "TINYFISH_API_KEY", "tavily": "TAVILY_API_KEY",
		"exa": "EXA_API_KEY", "parallel": "PARALLEL_API_KEY", "firecrawl": "FIRECRAWL_API_KEY",
	}[id]
}

// ValidateBaseURL accepts HTTPS remotes and HTTP loopback only. Credentials,
// query strings and fragments are refused; private non-loopback IPs are too.
func ValidateBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := u.Hostname()
	switch u.Scheme {
	case "http":
		return host == "localhost" || host == "127.0.0.1" || host == "::1"
	case "https":
		if ip := net.ParseIP(host); ip != nil && ip.IsPrivate() {
			return false
		}
		return true
	default:
		return false
	}
}

// ErrorKind is the typed failure taxonomy shared by adapters and the tool.
type ErrorKind string

const (
	ErrorAuth            ErrorKind = "auth"
	ErrorConfig          ErrorKind = "config"
	ErrorQuota           ErrorKind = "quota"
	ErrorTransient       ErrorKind = "transient"
	ErrorNetwork         ErrorKind = "network"
	ErrorUnsupported     ErrorKind = "unsupported"
	ErrorInvalidResponse ErrorKind = "invalid_response"
)

var kindRank = map[ErrorKind]int{
	ErrorAuth: 7, ErrorConfig: 6, ErrorQuota: 5,
	ErrorTransient: 4, ErrorNetwork: 3, ErrorInvalidResponse: 2, ErrorUnsupported: 1,
}

// Error is the tool-facing failure. It is never a raw provider error.
type Error struct {
	Kind    ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

// ProviderError carries the classification from one adapter attempt.
type ProviderError struct {
	Kind       ErrorKind
	Status     int
	Message    string
	RetryAfter time.Duration
}

func (e *ProviderError) Error() string { return e.Message }

// Query is the provider-neutral search request. Domain filters are
// best-effort: no adapter rewrites them into query syntax.
type Query struct {
	Text           string
	NumResults     int
	Recency        string
	IncludeDomains []string
	ExcludeDomains []string
}

// Result is one normalized Search result (GLOSSARY.md).
type Result struct {
	Title     string `json:"title"`
	URL       string `json:"url"`
	Excerpt   string `json:"excerpt,omitempty"`
	Published string `json:"published,omitempty"`
	Provider  string `json:"provider"`
}

// Provider is implemented by each adapter. NeedsKey reports whether the
// provider requires a credential to be usable.
type Provider interface {
	ID() string
	NeedsKey() bool
	Search(ctx context.Context, q Query, key string) ([]Result, error)
}

type providerFunc struct {
	id       string
	needsKey bool
	search   func(context.Context, Query, string) ([]Result, error)
}

func (p providerFunc) ID() string     { return p.id }
func (p providerFunc) NeedsKey() bool { return p.needsKey }
func (p providerFunc) Search(ctx context.Context, q Query, key string) ([]Result, error) {
	return p.search(ctx, q, key)
}

// Chain tries providers in order, skipping unavailable ones.
type Chain struct {
	mu       sync.Mutex
	order    []Provider
	keys     map[string]string
	enabled  map[string]bool
	cooldown map[string]time.Time
	disabled map[string]bool
	now      func() time.Time
}

func New(order []Provider, keys map[string]string, enabled map[string]bool) *Chain {
	if keys == nil {
		keys = map[string]string{}
	}
	if enabled == nil {
		enabled = map[string]bool{}
	}
	return &Chain{
		order: append([]Provider(nil), order...), keys: keys, enabled: enabled,
		cooldown: map[string]time.Time{}, disabled: map[string]bool{}, now: time.Now,
	}
}

// SetNow is used by tests to make cooldowns deterministic.
func (c *Chain) SetNow(now func() time.Time) { c.now = now }

// Search returns the id of the provider that answered and normalized results.
func (c *Chain) Search(ctx context.Context, q Query) (string, []Result, error) {
	ctx, cancel := context.WithTimeout(ctx, SearchTimeout)
	defer cancel()
	now := c.now
	if now == nil {
		now = time.Now
	}
	var worst ErrorKind
	for _, p := range c.order {
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		id := p.ID()
		c.mu.Lock()
		enabled := true
		if v, ok := c.enabled[id]; ok {
			enabled = v
		}
		skip := c.disabled[id] || !enabled || (c.needsKey(p) && strings.TrimSpace(c.keys[id]) == "")
		if until, ok := c.cooldown[id]; ok && now().Before(until) {
			skip = true
		}
		c.mu.Unlock()
		if skip {
			continue
		}
		raw, err := p.Search(ctx, q, c.keys[id])
		if err == nil {
			out := normalize(raw, id, q.NumResults)
			if len(out) > 0 {
				return id, out, nil
			}
			err = &ProviderError{Kind: ErrorInvalidResponse, Message: "provider returned no results"}
		}
		kind := Classify(err)
		if kindRank[kind] > kindRank[worst] {
			worst = kind
		}
		c.applyCooldown(id, err, now())
	}
	if worst == "" {
		worst = ErrorConfig
	}
	return "", nil, &Error{Kind: worst, Message: "all web search providers failed; check Settings"}
}

func (c *Chain) needsKey(p Provider) bool { return p.NeedsKey() }

func (c *Chain) applyCooldown(id string, err error, now time.Time) {
	var pe *ProviderError
	if !errors.As(err, &pe) {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	switch pe.Kind {
	case ErrorAuth:
		c.disabled[id] = true
	case ErrorQuota:
		d := pe.RetryAfter
		if d <= 0 {
			if pe.Status == 402 {
				d = 15 * time.Minute
			} else {
				d = time.Minute
			}
		}
		c.cooldown[id] = now.Add(d)
	case ErrorConfig:
		c.disabled[id] = true
	case ErrorTransient, ErrorNetwork:
		c.cooldown[id] = now.Add(30 * time.Second)
	}
}

// Classify maps provider errors onto the shared taxonomy.
func Classify(err error) ErrorKind {
	var pe *ProviderError
	if errors.As(err, &pe) && pe.Kind != "" {
		return pe.Kind
	}
	if err == nil {
		return ""
	}
	return ErrorNetwork
}

func canonicalURL(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", false
	}
	u.Fragment = ""
	u.Host = strings.ToLower(u.Host)
	path := strings.TrimRight(u.EscapedPath(), "/")
	if path == "" {
		path = "/"
	}
	query := ""
	if u.RawQuery != "" {
		query = "?" + u.RawQuery
	}
	return u.Scheme + "://" + u.Host + path + query, true
}

func normalize(raw []Result, provider string, limit int) []Result {
	if limit <= 0 {
		limit = 10
	}
	seen := map[string]bool{}
	out := make([]Result, 0, min(len(raw), limit))
	for _, item := range raw {
		key, ok := canonicalURL(item.URL)
		if !ok || seen[key] {
			continue
		}
		seen[key] = true
		item.URL = strings.TrimSpace(item.URL)
		item.Provider = provider
		if item.Title = strings.TrimSpace(item.Title); item.Title == "" {
			if u, err := url.Parse(item.URL); err == nil {
				item.Title = u.Host
			}
		}
		if len([]rune(item.Excerpt)) > 600 {
			item.Excerpt = string([]rune(item.Excerpt)[:600])
		}
		item.Published = normalizeDate(item.Published)
		out = append(out, item)
		if len(out) >= limit {
			break
		}
	}
	return out
}

func normalizeDate(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	for _, layout := range []string{"2006-01-02", time.RFC3339, "2006-01-02T15:04:05Z07:00", "Mon, 02 Jan 2006 15:04:05 MST"} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC().Format("2006-01-02")
		}
	}
	return ""
}

func statusKind(status int) ErrorKind {
	switch {
	case status == 401 || status == 403:
		return ErrorAuth
	case status == 402 || status == 429 || status == 432 || status == 433 || status == 434:
		return ErrorQuota
	case status == 404 || status == 405 || status == 501 || status == 400 || status == 422:
		return ErrorUnsupported
	case status == 408 || status == 425 || status >= 500:
		return ErrorTransient
	default:
		return ErrorInvalidResponse
	}
}
