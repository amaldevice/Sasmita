package anthropic

import "testing"

func TestEndpointURL(t *testing.T) {
	tests := []struct {
		base   string
		suffix string
		want   string
	}{
		{"https://api.anthropic.com/v1", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.anthropic.com", "/messages", "https://api.anthropic.com/v1/messages"},
		{"https://api.orvix.id/v1/", "/models", "https://api.orvix.id/v1/models"},
		{"http://127.0.0.1:8080", "/messages", "http://127.0.0.1:8080/v1/messages"},
	}
	for _, tc := range tests {
		if got := endpointURL(tc.base, tc.suffix); got != tc.want {
			t.Errorf("endpointURL(%q, %q) = %q, want %q", tc.base, tc.suffix, got, tc.want)
		}
	}
}
