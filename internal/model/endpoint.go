package model

import (
	"net/url"
	"regexp"
	"strings"
)

// versionSegment matches an API version path segment such as v1, v4 or v1beta.
var versionSegment = regexp.MustCompile(`^v\d+[a-z]*\d*$`)

// EndpointURL joins a configured base URL with an API path. A base URL that
// already names an API version anywhere in its path (https://x/v1,
// https://x/api/paas/v4, https://x/v1beta/openai) is used as is; a bare host or
// prefix (https://api.openai.com, https://x/anthropic) gets /v1, which is where
// both OpenAI- and Anthropic-compatible servers mount their routes by default.
func EndpointURL(base, suffix string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(base), "/")
	path := trimmed
	if u, err := url.Parse(trimmed); err == nil {
		path = u.Path
	}
	for _, segment := range strings.Split(path, "/") {
		if versionSegment.MatchString(strings.ToLower(segment)) {
			return trimmed + suffix
		}
	}
	return trimmed + "/v1" + suffix
}
