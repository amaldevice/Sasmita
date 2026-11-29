package openai

import "testing"

func TestEndpointURL(t *testing.T) {
	tests := []struct {
		base   string
		suffix string
		want   string
	}{
		{"https://api.orvix.id/v1", "/models", "https://api.orvix.id/v1/models"},
		{"https://api.orvix.id/v1/", "/chat/completions", "https://api.orvix.id/v1/chat/completions"},
		{"https://api.openai.com", "/chat/completions", "https://api.openai.com/v1/chat/completions"},
		{"http://127.0.0.1:8080/", "/models", "http://127.0.0.1:8080/v1/models"},
	}
	for _, tc := range tests {
		if got := endpointURL(tc.base, tc.suffix); got != tc.want {
			t.Errorf("endpointURL(%q, %q) = %q, want %q", tc.base, tc.suffix, got, tc.want)
		}
	}
}
