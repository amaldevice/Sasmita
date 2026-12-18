package genui

import (
	"strings"
	"testing"
)

func TestOpenUIInlinePromptCoversTier1Components(t *testing.T) {
	prompt := OpenUIInlinePrompt()
	if prompt == "" {
		t.Fatal("OpenUIInlinePrompt returned empty string")
	}
	required := []string{
		"openui-lang",
		"UIBlock(",
		"KPI(",
		"Chart(",
		"Table(",
		"Callout(",
		"Timeline(",
		"EvidenceStrip(",
		"Mermaid(",
		"Math(",
		"Map(",
		"QuoteCheck(",
	}
	for _, needle := range required {
		if !strings.Contains(prompt, needle) {
			t.Fatalf("OpenUIInlinePrompt missing %q", needle)
		}
	}
}
