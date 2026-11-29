package openai

import "strings"

// endpointURL joins a configured base URL with an OpenAI-compatible path.
// A base URL may include /v1 (for example https://api.orvix.id/v1) or omit it;
// both forms must resolve to the same endpoints.
func endpointURL(base, suffix string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + suffix
	}
	return trimmed + "/v1" + suffix
}
