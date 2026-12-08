package modes

import (
	"encoding/json"

	"github.com/amaldevice/sasmita/internal/domain"
)

// ActiveHistory derives the active-context view for one run from canonical
// history. Canonical messages are never mutated: a Mode contributes a static
// instruction message, and blocks belonging to a different provider are left
// out so they cannot corrupt the new provider's byte-stable wire request
// (TAD §9.3, §10.1; GLOSSARY "active context").
//
// targetProvider is a domain.ProviderKind; an empty value preserves every raw
// block for adapters that do not declare their wire format. A MediaAcceptance
// decides which media kinds the target can carry; a nil value preserves every
// media part.
func ActiveHistory(history []domain.Message, mode Mode, targetProvider domain.ProviderKind, accepts MediaAcceptance) []domain.Message {
	out := make([]domain.Message, 0, len(history)+1)
	if mode.Instructions != "" {
		out = append(out, domain.Message{
			Role: domain.RoleSystem, Content: domain.TextContent(mode.Instructions),
		})
	}
	for _, m := range history {
		view := m
		view.Content = make([]domain.ContentPart, 0, len(m.Content))
		for _, part := range m.Content {
			if len(part.Raw) > 0 && isForeignBlock(part.Raw, targetProvider) {
				continue
			}
			// Media the target cannot accept becomes one text line in the
			// derived view. The canonical message is never written to (#67).
			if domain.IsMedia(part) && accepts != nil && !accepts(part.Type) {
				part = domain.ContentPart{
					Type: "text",
					Text: part.MediaDescription() + " (not supported by this model)",
				}
			}
			part.Raw = append(json.RawMessage(nil), part.Raw...)
			view.Content = append(view.Content, part)
		}
		if len(view.Content) == 0 {
			view.Content = domain.TextContent("")
		}
		out = append(out, view)
	}
	return out
}

// MediaAcceptance reports whether a target can natively carry a media kind.
// A nil acceptance preserves every media part.
type MediaAcceptance func(kind string) bool

// isForeignBlock detects blocks the target provider cannot replay. Anthropic
// thinking/signature blocks are not valid on an OpenAI-compatible wire request;
// they are never rewritten into text (which would leak reasoning). Neutral
// tool_use/tool_result blocks are replayable by both adapters and stay in the
// derived active context. An ACP agent receives a plain-text transcript, so
// every stored wire payload is foreign: all Raw blocks are dropped while text
// and accepted media parts stay intact.
func isForeignBlock(raw json.RawMessage, target domain.ProviderKind) bool {
	if target == "" {
		return false
	}
	if target == domain.ProviderACP {
		return true
	}
	var probe struct {
		Type      string `json:"type"`
		Signature string `json:"signature"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		return false
	}
	if target == domain.ProviderOpenAICompatible {
		switch probe.Type {
		case "thinking", "redacted_thinking":
			return true
		}
		return probe.Signature != ""
	}
	return false
}
