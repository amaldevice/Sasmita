package domain

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestDeriveConversationTitleCleansWhitespace(t *testing.T) {
	if got := DeriveConversationTitle("  Hello\n\nworld  "); got != "Hello world" {
		t.Fatalf("title = %q, want %q", got, "Hello world")
	}
	if got := DeriveConversationTitle("   \n\t "); got != "" {
		t.Fatalf("blank text title = %q, want empty", got)
	}
}

func TestDeriveConversationTitleTruncates(t *testing.T) {
	text := strings.Repeat("word ", 40)
	got := DeriveConversationTitle(text)
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("long title = %q, want an ellipsis suffix", got)
	}
	if n := utf8.RuneCountInString(got); n > maxAutoTitleRunes+1 {
		t.Fatalf("long title has %d runes, want at most %d", n, maxAutoTitleRunes+1)
	}
}

func TestIsPlaceholderConversationTitle(t *testing.T) {
	for _, title := range []string{"New chat", "Percakapan baru", "  New chat ", ""} {
		if !IsPlaceholderConversationTitle(title) {
			t.Errorf("IsPlaceholderConversationTitle(%q) = false, want true", title)
		}
	}
	for _, title := range []string{"Budget review", "New chats", "Percakapan"} {
		if IsPlaceholderConversationTitle(title) {
			t.Errorf("IsPlaceholderConversationTitle(%q) = true, want false", title)
		}
	}
}
