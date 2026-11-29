package anthropic

import "strings"

// endpointURL joins a configured base URL with an Anthropic-compatible path.
// A base URL may include /v1 or omit it; both forms must resolve identically.
func endpointURL(base, suffix string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(trimmed, "/v1") {
		return trimmed + suffix
	}
	return trimmed + "/v1" + suffix
}
