package domain

import "strings"

// maxAutoTitleRunes bounds an auto-generated conversation title so the sidebar
// and header stay one line. It is a rune count, not bytes.
const maxAutoTitleRunes = 60

// placeholderConversationTitles are the localized default titles the UI creates
// a new conversation with (frontend/src/lib/i18n.svelte.ts `newTitle`). Auto
// titling only replaces one of these; a title the user chose is never touched.
var placeholderConversationTitles = []string{"New chat", "Percakapan baru"}

// IsPlaceholderConversationTitle reports whether a title is still the default
// placeholder. An empty title is treated as unset and therefore replaceable.
func IsPlaceholderConversationTitle(title string) bool {
	title = strings.TrimSpace(title)
	if title == "" {
		return true
	}
	for _, placeholder := range placeholderConversationTitles {
		if title == placeholder {
			return true
		}
	}
	return false
}

// DeriveConversationTitle turns the first user message into a concise title.
// It is local and deterministic: no provider call, so it cannot cost tokens or
// fail a turn. Long text is cut at a word boundary and marked with an ellipsis.
func DeriveConversationTitle(text string) string {
	clean := strings.Join(strings.Fields(text), " ")
	runes := []rune(clean)
	if len(runes) <= maxAutoTitleRunes {
		return clean
	}
	cut := maxAutoTitleRunes
	for cut > 0 && runes[cut] != ' ' {
		cut--
	}
	if cut == 0 {
		cut = maxAutoTitleRunes
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}
