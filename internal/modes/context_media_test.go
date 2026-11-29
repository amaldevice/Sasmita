package modes_test

import (
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/modes"
)

func mediaHistory() []domain.Message {
	return []domain.Message{{
		Role: domain.RoleUser,
		Content: []domain.ContentPart{
			{Type: "text", Text: "what is this?"},
			{Type: "image", MediaID: "media-1", MIME: "image/png", Name: "whiteboard.png", Width: 6, Height: 4},
		},
	}}
}

// The active context stands in for media a target cannot accept with one line
// naming the kind and file name. Canonical history keeps the media part, so the
// UI can still render it (GLOSSARY "active context" vs "canonical history").
func TestActiveHistoryReplacesUnsupportedMediaWithOneLinePlaceholder(t *testing.T) {
	history := mediaHistory()
	rejectAll := func(string) bool { return false }

	view := modes.ActiveHistory(history, modes.Mode{}, domain.ProviderKind("text-only"), rejectAll)
	if len(view) != 1 || len(view[0].Content) != 2 {
		t.Fatalf("active context content = %+v", view)
	}
	if view[0].Content[0].Text != "what is this?" {
		t.Fatalf("text part was changed: %+v", view[0].Content[0])
	}
	placeholder := view[0].Content[1]
	if placeholder.Type != "text" || placeholder.MediaID != "" {
		t.Fatalf("media part was not replaced by text: %+v", placeholder)
	}
	for _, want := range []string{"image", "whiteboard.png"} {
		if !strings.Contains(placeholder.Text, want) {
			t.Fatalf("placeholder %q does not name %q", placeholder.Text, want)
		}
	}
	if strings.Contains(placeholder.Text, "\n") {
		t.Fatalf("placeholder is not one line: %q", placeholder.Text)
	}
	if history[0].Content[1].Type != "image" || history[0].Content[1].Name != "whiteboard.png" {
		t.Fatalf("canonical history was mutated: %+v", history[0].Content)
	}
}

func TestActiveHistoryKeepsMediaTheTargetAccepts(t *testing.T) {
	history := mediaHistory()
	acceptImages := func(kind string) bool { return kind == "image" }

	view := modes.ActiveHistory(history, modes.Mode{}, domain.ProviderOpenAICompatible, acceptImages)
	if len(view) != 1 || len(view[0].Content) != 2 || view[0].Content[1].Type != "image" {
		t.Fatalf("accepted media was replaced: %+v", view)
	}
	for _, part := range view[0].Content {
		if part.Type == "text" && strings.Contains(part.Text, "not supported") {
			t.Fatalf("unexpected placeholder: %q", part.Text)
		}
	}
}

func TestActiveHistoryWithNoAcceptancePreservesMedia(t *testing.T) {
	view := modes.ActiveHistory(mediaHistory(), modes.Mode{}, "", nil)
	if len(view) != 1 || len(view[0].Content) != 2 || view[0].Content[1].Type != "image" {
		t.Fatalf("undeclared target dropped media: %+v", view)
	}
}
