package openai_test

import (
	"bytes"
	"encoding/json"
	"math/rand"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

type streamSeq struct {
	Turns []string
}

func (streamSeq) Generate(r *rand.Rand, _ int) reflect.Value {
	n := 1 + r.Intn(6)
	turns := make([]string, n)
	for i := range turns {
		turns[i] = "turn-" + string(rune('a'+r.Intn(26))) + string(rune('0'+i))
	}
	return reflect.ValueOf(streamSeq{Turns: turns})
}

// Bug fix 676c308 / 461d731: EncodeRequest must be byte-deterministic across
// repeated serializations even with tool definitions present, and appending a new
// turn must preserve StableRequestPrefix.
func TestPropertyOpenAIDeterministicEncodeAndAppendPrefix(t *testing.T) {
	tools := []model.ToolDefinition{{
		Name:        "search",
		Description: "web search",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`),
	}}

	err := quick.Check(func(seq streamSeq) bool {
		msgs := []model.Message{{Role: "system", Content: "You are Sasmita."}}
		for i, txt := range seq.Turns {
			role := "user"
			if i%2 == 1 {
				role = "assistant"
			}
			msgs = append(msgs, model.Message{Role: role, Content: txt})
		}

		req := model.StreamRequest{
			Model:    "gpt-4o",
			Tools:    tools,
			Messages: msgs,
		}
		b1, err1 := openai.EncodeRequest(req)
		b2, err2 := openai.EncodeRequest(req)
		if err1 != nil || err2 != nil || !bytes.Equal(b1, b2) {
			return false
		}

		p1 := openai.StableRequestPrefix(req)
		reqExtended := req
		reqExtended.Messages = append(append([]model.Message(nil), msgs...), model.Message{
			Role:    "user",
			Content: "follow-up turn",
		})
		bExtended, err3 := openai.EncodeRequest(reqExtended)
		return err3 == nil && len(p1) > 0 && bytes.HasPrefix(bExtended, p1)
	}, &quick.Config{MaxCount: 100})
	if err != nil {
		t.Fatal(err)
	}
}
