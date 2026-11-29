package model

import "testing"

func TestEndpointURL(t *testing.T) {
	tests := []struct {
		name   string
		base   string
		suffix string
		want   string
	}{
		{"v1 kept", "https://api.orvix.id/v1", "/models", "https://api.orvix.id/v1/models"},
		{"trailing slash", "https://api.orvix.id/v1/", "/chat/completions", "https://api.orvix.id/v1/chat/completions"},
		{"bare host gets v1", "https://api.openai.com", "/chat/completions", "https://api.openai.com/v1/chat/completions"},
		{"local host gets v1", "http://127.0.0.1:8080/", "/models", "http://127.0.0.1:8080/v1/models"},
		{"nested v1", "https://openrouter.ai/api/v1", "/chat/completions", "https://openrouter.ai/api/v1/chat/completions"},
		{"gemini v1beta prefix", "https://generativelanguage.googleapis.com/v1beta/openai/", "/chat/completions", "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"},
		{"zai v4", "https://api.z.ai/api/paas/v4", "/chat/completions", "https://api.z.ai/api/paas/v4/chat/completions"},
		{"azure v1", "https://res.openai.azure.com/openai/v1", "/models", "https://res.openai.azure.com/openai/v1/models"},
		{"anthropic prefix gets v1", "https://api.moonshot.ai/anthropic", "/messages", "https://api.moonshot.ai/anthropic/v1/messages"},
		{"host named like a version is not a path", "https://v2.example.com", "/models", "https://v2.example.com/v1/models"},
		{"word starting with v is not a version", "https://x.example/vendor", "/models", "https://x.example/vendor/v1/models"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := EndpointURL(tc.base, tc.suffix); got != tc.want {
				t.Errorf("EndpointURL(%q, %q) = %q, want %q", tc.base, tc.suffix, got, tc.want)
			}
		})
	}
}
