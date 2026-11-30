package openai_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
)

func openAIScriptServer(t *testing.T, lines ...string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, line := range lines {
			fmt.Fprint(w, "data: "+line+"\n\n")
		}
	}))
}

func quoteJSON(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func collectOpenAIStream(t *testing.T, lines ...string) ([]string, []model.ToolCall, [][]json.RawMessage, []model.Usage) {
	t.Helper()
	srv := openAIScriptServer(t, lines...)
	defer srv.Close()
	adapter := openai.Adapter{BaseURL: srv.URL, APIKey: "key", ProviderID: "openai"}
	var deltas []string
	var tools []model.ToolCall
	var blocks [][]json.RawMessage
	var usages []model.Usage
	err := adapter.Stream(t.Context(), model.StreamRequest{
		Model: "gpt-test", Messages: []model.Message{{Role: "user", Content: "hi"}},
	}, func(ev model.StreamEvent) {
		switch ev.Kind {
		case model.EventTextDelta:
			deltas = append(deltas, ev.Text)
		case model.EventToolUse:
			tools = append(tools, *ev.ToolCall)
		case model.EventContentBlocks:
			blocks = append(blocks, ev.ContentBlocks)
		case model.EventUsage:
			usages = append(usages, *ev.Usage)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return deltas, tools, blocks, usages
}

// Tool calls arrive fragmentary and out of index order; both the emitted tool
// calls and the raw blocks must be assembled in index order. Usage, when the
// provider repeats it, is emitted once.
func TestOpenAIStreamAccumulatesInterleavedToolCalls(t *testing.T) {
	deltas, tools, blocks, usages := collectOpenAIStream(t,
		`{"choices":[{"delta":{"content":"Hel"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"id":"t1","type":"function","function":{"name":"query_table","arguments":"{\"sq"}}]}}]}`,
		`{"choices":[{"delta":{"content":"lo"}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"id":"t0","type":"function","function":{"name":"calculator","arguments":"{\"expression\":\""}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"l\":\"select 1\"}"}}]}}]}`,
		`{"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"6*7\"}"}}]}}]}`,
		`{"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2,"prompt_tokens_details":{"cached_tokens":3}}}`,
		`{"choices":[],"usage":{"prompt_tokens":8,"completion_tokens":2}}`,
		`[DONE]`,
	)

	if got := strings.Join(deltas, ""); got != "Hello" {
		t.Fatalf("deltas = %q, want Hello", got)
	}
	if len(tools) != 2 {
		t.Fatalf("tool calls = %d, want 2", len(tools))
	}
	if tools[0].ID != "t0" || tools[0].Name != "calculator" || string(tools[0].Input) != `{"expression":"6*7"}` {
		t.Fatalf("tool 0 = %+v", tools[0])
	}
	if tools[1].ID != "t1" || tools[1].Name != "query_table" || string(tools[1].Input) != `{"sql":"select 1"}` {
		t.Fatalf("tool 1 = %+v", tools[1])
	}
	if len(blocks) != 1 || len(blocks[0]) != 2 {
		t.Fatalf("content block events = %d, blocks = %d, want 1/2", len(blocks), len(blocks[0]))
	}
	var ids []string
	for _, raw := range blocks[0] {
		var block struct {
			Type  string          `json:"type"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		}
		if err := json.Unmarshal(raw, &block); err != nil {
			t.Fatalf("block %s: %v", raw, err)
		}
		if block.Type != "tool_use" {
			t.Fatalf("block type = %q, want tool_use", block.Type)
		}
		ids = append(ids, block.ID)
	}
	if fmt.Sprint(ids) != fmt.Sprint([]string{"t0", "t1"}) {
		t.Fatalf("block ids = %v, want [t0 t1]", ids)
	}
	if len(usages) != 1 {
		t.Fatalf("usage events = %d, want 1", len(usages))
	}
	if usages[0].InputTokens != 8 || usages[0].OutputTokens != 2 || usages[0].CacheReadTokens != 3 {
		t.Fatalf("usage = %+v", usages[0])
	}
}

func TestOpenAIStreamArbitraryChunkBoundaries(t *testing.T) {
	const text = "Interleaved deltas must reassemble exactly."
	const arguments0 = `{"expression":"6*7"}`
	const arguments1 = `{"sql":"select 42"}`
	for seed := int64(0); seed < 6; seed++ {
		rng := rand.New(rand.NewSource(seed))
		var lines []string
		textPos, argPos := 0, 0
		for textPos < len(text) || argPos < len(arguments0)+len(arguments1) {
			if textPos < len(text) && (argPos >= len(arguments0)+len(arguments1) || rng.Intn(2) == 0) {
				n := 1 + rng.Intn(4)
				if n > len(text)-textPos {
					n = len(text) - textPos
				}
				fragment := text[textPos : textPos+n]
				textPos += n
				lines = append(lines, `{"choices":[{"delta":{"content":`+quoteJSON(t, fragment)+`}}]}`)
				continue
			}
			index := 0
			arguments := arguments0
			if argPos >= len(arguments0) {
				index = 1
				arguments = arguments1
			}
			offset := argPos
			if index == 1 {
				offset -= len(arguments0)
			}
			n := 1 + rng.Intn(4)
			if n > len(arguments)-offset {
				n = len(arguments) - offset
			}
			fragment := arguments[offset : offset+n]
			argPos += n
			call := `{"index":` + fmt.Sprint(index) + `,"function":{"arguments":` + quoteJSON(t, fragment) + `}}`
			if offset == 0 {
				id := "t0"
				name := "calculator"
				if index == 1 {
					id, name = "t1", "query_table"
				}
				call = `{"index":` + fmt.Sprint(index) + `,"id":"` + id + `","type":"function","function":{"name":"` + name + `","arguments":` + quoteJSON(t, fragment) + `}}`
			}
			lines = append(lines, `{"choices":[{"delta":{"tool_calls":[`+call+`]}}]}`)
		}
		lines = append(lines,
			`{"choices":[],"usage":{"prompt_tokens":4,"completion_tokens":2}}`,
			`[DONE]`,
		)
		deltas, tools, blocks, usages := collectOpenAIStream(t, lines...)
		if got := strings.Join(deltas, ""); got != text {
			t.Fatalf("seed %d: text = %q, want %q", seed, got, text)
		}
		if len(tools) != 2 || string(tools[0].Input) != arguments0 || string(tools[1].Input) != arguments1 {
			t.Fatalf("seed %d: tools = %+v", seed, tools)
		}
		if len(blocks) != 1 || len(blocks[0]) != 2 {
			t.Fatalf("seed %d: blocks = %d/%d", seed, len(blocks), len(blocks[0]))
		}
		if len(usages) != 1 {
			t.Fatalf("seed %d: usage events = %d, want 1", seed, len(usages))
		}
	}
}
