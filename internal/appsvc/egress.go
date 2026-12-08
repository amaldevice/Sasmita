package appsvc

import (
	"context"
	"net/url"
	"strings"

	"github.com/amaldevice/sasmita/internal/domain"
)

// loopbackHosts are the base-URL hosts that keep media on this Mac (TAD §15).
var loopbackHosts = map[string]bool{
	"localhost": true,
	"127.0.0.1": true,
	"::1":       true,
}

// isLoopbackBaseURL reports whether a profile's base URL points at a local
// server. An unparseable URL is treated as remote so the notice keeps meaning.
func isLoopbackBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return false
	}
	return loopbackHosts[strings.ToLower(u.Hostname())]
}

// remoteProviderLabel names the provider for a run that sends media off this
// Mac. A loopback profile, an ACP profile (local subscription agent, no
// base URL) — or the shell's single, unnamed adapter — yields an
// empty label and therefore no egress event.
func (s *Service) remoteProviderLabel(ctx context.Context, providerID string) string {
	if providerID == "" {
		return ""
	}
	profile, err := s.store.GetProviderProfile(ctx, providerID)
	if err != nil || profile.Kind == domain.ProviderACP || isLoopbackBaseURL(profile.BaseURL) {
		return ""
	}
	if label := strings.TrimSpace(profile.DisplayName); label != "" {
		return label
	}
	return string(profile.Kind)
}
