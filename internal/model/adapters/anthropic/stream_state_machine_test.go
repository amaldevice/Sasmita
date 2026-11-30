package anthropic_test

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
)

func anthropicScriptServer(t *testing.T, lines ...string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, line := range lines {
			fmt.Fprint(w, "data: "+line+"\n\n")
		}
	}))
}

func jsonString(t *testing.T, value string) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func collectAnthropicStream(t *testing.T, lines ...string) ([]string, []model.ToolCall, [][]json.RawMessage, []model.Usage) {
	t.Helper()
	srv := anthropicScriptServer(t, lines...)
	defer srv.Close()
	adapter := anthropic.Adapter{BaseURL: srv.URL, APIKey: "key", ProviderID: "anthropic"}
	var deltas []string
	var tools []model.ToolCall
	var blocks [][]json.RawMessage
	var usages []model.Usage
	err := adapter.Stream(t.Context(), model.StreamRequest{
		Model: "claude-test", Messages: []model.Message{{Role: "user", Content: "hi"}},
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

// Interleaved blocks must be accumulated per index, emitted in index order,
// and usage must be finalized exactly once even when a provider repeats the
// terminal usage event.
func TestAnthropicStreamAccumulatesInterleavedBlocks(t *testing.T) {
	deltas, tools, blocks, usages := collectAnthropicStream(t,
		`{"type":"message_start","message":{"usage":{"input_tokens":5,"cache_read_input_tokens":1,"cache_creation_input_tokens":2}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Hello"}}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"tu-1","name":"calculator"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"exp"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":" world"}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"ression\":\"1+1\"}"}}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"thinking","thinking":""}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"thinking_delta","thinking":"plan"}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"signature_delta","signature":"sig"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_stop","index":2}`,
		`{"type":"message_delta","usage":{"output_tokens":4}}`,
		`{"type":"message_stop"}`,
		`{"type":"message_delta","usage":{"output_tokens":9}}`,
	)

	if got := strings.Join(deltas, ""); got != "Hello world" {
		t.Fatalf("deltas = %q, want %q", got, "Hello world")
	}
	if len(tools) != 1 {
		t.Fatalf("tool calls = %d, want 1", len(tools))
	}
	if tools[0].ID != "tu-1" || tools[0].Name != "calculator" {
		t.Fatalf("tool call = %+v", tools[0])
	}
	var input any
	if err := json.Unmarshal(tools[0].Input, &input); err != nil {
		t.Fatalf("tool input %s: %v", tools[0].Input, err)
	}
	if fmt.Sprint(input) != "map[expression:1+1]" {
		t.Fatalf("tool input = %v, want expression 1+1", input)
	}
	if len(blocks) != 1 || len(blocks[0]) != 3 {
		t.Fatalf("content block events = %d, blocks = %d, want 1/3", len(blocks), len(blocks[0]))
	}
	type parsedBlock struct {
		Type      string          `json:"type"`
		Text      string          `json:"text"`
		Thinking  string          `json:"thinking"`
		Signature string          `json:"signature"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
	}
	var parsed []parsedBlock
	for _, raw := range blocks[0] {
		var block parsedBlock
		if err := json.Unmarshal(raw, &block); err != nil {
			t.Fatalf("block %s: %v", raw, err)
		}
		parsed = append(parsed, block)
	}
	if parsed[0].Type != "text" || parsed[0].Text != "Hello world" {
		t.Fatalf("block 0 = %+v", parsed[0])
	}
	if parsed[1].Type != "tool_use" || parsed[1].ID != "tu-1" || parsed[1].Name != "calculator" || string(parsed[1].Input) != `{"expression":"1+1"}` {
		t.Fatalf("block 1 = %+v", parsed[1])
	}
	if parsed[2].Type != "thinking" || parsed[2].Thinking != "plan" || parsed[2].Signature != "sig" {
		t.Fatalf("block 2 = %+v", parsed[2])
	}
	if len(usages) != 1 {
		t.Fatalf("usage events = %d, want 1", len(usages))
	}
	want := model.Usage{InputTokens: 5, OutputTokens: 4, CacheReadTokens: 1, CacheWriteTokens: 2, UncachedTokens: 5}
	if usages[0].InputTokens != want.InputTokens || usages[0].OutputTokens != want.OutputTokens ||
		usages[0].CacheReadTokens != want.CacheReadTokens || usages[0].CacheWriteTokens != want.CacheWriteTokens ||
		usages[0].UncachedTokens != want.UncachedTokens {
		t.Fatalf("usage = %+v, want %+v", usages[0], want)
	}
}

// Regardless of where the provider splits text and tool JSON fragments, the
// accumulator must rebuild the exact original strings.
func TestAnthropicStreamArbitraryChunkBoundaries(t *testing.T) {
	const text = "Interleaved deltas must reassemble exactly."
	const arguments = `{"sql":"select 42","limit":1}`
	for seed := int64(0); seed < 6; seed++ {
		rng := rand.New(rand.NewSource(seed))
		lines := []string{
			`{"type":"message_start","message":{"usage":{"input_tokens":1}}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"tu","name":"query_table"}}`,
		}
		textPos, argPos := 0, 0
		for textPos < len(text) || argPos < len(arguments) {
			if textPos < len(text) && (argPos >= len(arguments) || rng.Intn(2) == 0) {
				n := 1 + rng.Intn(4)
				if n > len(text)-textPos {
					n = len(text) - textPos
				}
				fragment := text[textPos : textPos+n]
				textPos += n
				lines = append(lines, `{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+jsonString(t, fragment)+`}}`)
				continue
			}
			n := 1 + rng.Intn(4)
			if n > len(arguments)-argPos {
				n = len(arguments) - argPos
			}
			fragment := arguments[argPos : argPos+n]
			argPos += n
			lines = append(lines, `{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":`+jsonString(t, fragment)+`}}`)
		}
		lines = append(lines,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"message_stop"}`,
		)
		deltas, tools, blocks, usages := collectAnthropicStream(t, lines...)
		if got := strings.Join(deltas, ""); got != text {
			t.Fatalf("seed %d: text = %q, want %q", seed, got, text)
		}
		if len(tools) != 1 || string(tools[0].Input) != arguments {
			t.Fatalf("seed %d: tools = %+v, want input %s", seed, tools, arguments)
		}
		if len(blocks) != 1 || len(blocks[0]) != 2 {
			t.Fatalf("seed %d: blocks = %d/%d", seed, len(blocks), len(blocks[0]))
		}
		if len(usages) != 1 {
			t.Fatalf("seed %d: usage events = %d, want 1", seed, len(usages))
		}
	}
}
