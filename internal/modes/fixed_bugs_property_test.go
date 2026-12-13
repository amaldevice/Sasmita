package modes_test

import (
	"encoding/json"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/modes"
)

type historyBlockSpec struct {
	ForeignTypes []string
	KeepTexts    []string
}

func (historyBlockSpec) Generate(r *rand.Rand, _ int) reflect.Value {
	n := 1 + r.Intn(6)
	types := make([]string, n)
	texts := make([]string, n)
	candidates := []string{"thinking", "redacted_thinking", "signature", "tool_use", "tool_result"}
	for i := 0; i < n; i++ {
		types[i] = candidates[r.Intn(len(candidates))]
		texts[i] = "msg-" + string(rune('a'+i))
	}
	return reflect.ValueOf(historyBlockSpec{ForeignTypes: types, KeepTexts: texts})
}

// Bug fix 5f375a7: ActiveHistory must drop provider-foreign thinking/signature
// blocks when targeting OpenAICompatible while keeping canonical history
// completely immutable and preserving neutral tool_use/tool_result blocks.
func TestPropertyActiveHistoryFiltersForeignBlocksImmutably(t *testing.T) {
	err := quick.Check(func(spec historyBlockSpec) bool {
		history := make([]domain.Message, len(spec.ForeignTypes))
		for i, kind := range spec.ForeignTypes {
			var raw []byte
			switch kind {
			case "thinking":
				raw, _ = json.Marshal(map[string]string{"type": "thinking", "thinking": "secret", "signature": "sig1"})
			case "redacted_thinking":
				raw, _ = json.Marshal(map[string]string{"type": "redacted_thinking", "data": "opaque"})
			case "signature":
				raw, _ = json.Marshal(map[string]string{"type": "text", "text": "x", "signature": "sig2"})
			default:
				raw, _ = json.Marshal(map[string]string{"type": kind, "id": "id1", "name": "search"})
			}
			history[i] = domain.Message{
				ID:   spec.KeepTexts[i],
				Role: domain.RoleAssistant,
				Content: []domain.ContentPart{
					{Type: kind, Raw: raw},
					{Type: "text", Text: spec.KeepTexts[i]},
				},
			}
		}

		// Snapshot original canonical history lengths.
		origPartCounts := make([]int, len(history))
		for i, m := range history {
			origPartCounts[i] = len(m.Content)
		}

		activeOpenAI := modes.ActiveHistory(history, modes.Mode{}, domain.ProviderOpenAICompatible, nil)
		activeAnthropic := modes.ActiveHistory(history, modes.Mode{}, domain.ProviderAnthropicCompatible, nil)

		if len(activeOpenAI) != len(history) || len(activeAnthropic) != len(history) {
			return false
		}
		for i, kind := range spec.ForeignTypes {
			if len(history[i].Content) != origPartCounts[i] {
				return false
			}
			isForeign := kind == "thinking" || kind == "redacted_thinking" || kind == "signature"
			if isForeign {
				if len(activeOpenAI[i].Content) != 1 || activeOpenAI[i].Content[0].Type != "text" {
					return false
				}
			} else {
				if len(activeOpenAI[i].Content) != 2 {
					return false
				}
			}
			if len(activeAnthropic[i].Content) != 2 {
				return false
			}
		}
		return true
	}, &quick.Config{MaxCount: 100})
	if err != nil {
		t.Fatal(err)
	}
}
