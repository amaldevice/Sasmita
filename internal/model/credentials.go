package model

import "net/http"

// Auth schemes name the header that carries a provider API key. An empty
// scheme means the wire format's default.
const (
	AuthBearer  = "bearer"    // Authorization: Bearer <key> (OpenAI-compatible default)
	AuthXAPIKey = "x-api-key" // x-api-key: <key> (Anthropic-compatible default)
	AuthAPIKey  = "api-key"   // api-key: <key> (Azure OpenAI)
)

// SetCredentials applies a profile's extra headers, then its API key under
// scheme, or under fallback when scheme is empty. Extra headers never carry a
// credential (such names are rejected when a profile is saved), and the key is
// set last so no extra header can replace it. An empty key sends no
// credential header at all, which is what a local server expects.
func SetCredentials(h http.Header, headers map[string]string, scheme, fallback, key string) {
	for name, value := range headers {
		h.Set(name, value)
	}
	if key == "" {
		return
	}
	if scheme == "" {
		scheme = fallback
	}
	switch scheme {
	case AuthXAPIKey:
		h.Set("X-Api-Key", key)
	case AuthAPIKey:
		h.Set("Api-Key", key)
	default:
		h.Set("Authorization", "Bearer "+key)
	}
}
