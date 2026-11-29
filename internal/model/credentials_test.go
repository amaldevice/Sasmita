package model

import (
	"net/http"
	"testing"
)

func TestSetCredentials(t *testing.T) {
	tests := []struct {
		name               string
		scheme, fallback   string
		key                string
		wantHeader, wantIs string
		absent             []string
	}{
		{"fallback bearer", "", AuthBearer, "k", "Authorization", "Bearer k", []string{"X-Api-Key", "Api-Key"}},
		{"fallback x-api-key", "", AuthXAPIKey, "k", "X-Api-Key", "k", []string{"Authorization", "Api-Key"}},
		{"azure api-key", AuthAPIKey, AuthBearer, "k", "Api-Key", "k", []string{"Authorization", "X-Api-Key"}},
		{"bearer on anthropic wire", AuthBearer, AuthXAPIKey, "k", "Authorization", "Bearer k", []string{"X-Api-Key"}},
		{"no key sends nothing", AuthAPIKey, AuthBearer, "", "", "", []string{"Authorization", "X-Api-Key", "Api-Key"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h := http.Header{}
			SetCredentials(h, map[string]string{"HTTP-Referer": "https://sasmita.app"}, tc.scheme, tc.fallback, tc.key)
			if got := h.Get("Http-Referer"); got != "https://sasmita.app" {
				t.Fatalf("extra header = %q", got)
			}
			if tc.wantHeader != "" && h.Get(tc.wantHeader) != tc.wantIs {
				t.Fatalf("%s = %q, want %q", tc.wantHeader, h.Get(tc.wantHeader), tc.wantIs)
			}
			for _, name := range tc.absent {
				if h.Get(name) != "" {
					t.Fatalf("%s should be absent, got %q", name, h.Get(name))
				}
			}
		})
	}
}
