package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func reasoningService(t *testing.T, provider appsvc.Config, store *repositories.Store) *appsvc.Service {
	t.Helper()
	provider.NewID = newIDGenerator()
	return appsvc.New(store, provider)
}

func openReasoningStore(t *testing.T) *repositories.Store {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return repositories.New(db)
}

func reasoningText(events []domain.RunEvent) string {
	var b strings.Builder
	for _, ev := range events {
		if ev.Type != domain.EventModelReasoningDelta {
			continue
		}
		var p domain.ReasoningDeltaPayload
		if json.Unmarshal(ev.Payload, &p) == nil {
			b.WriteString(p.Text)
		}
	}
	return b.String()
}

// Seam 1: a reasoning model streams its Reasoning Trace live, the trace is
// persisted with the answer, and a reload returns it from the read model
// without ever replaying it into a later request (ticket #146).
func TestSeam1ReasoningTraceStreamsPersistsAndReloads(t *testing.T) {
	ctx := context.Background()
	store := openReasoningStore(t)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":"weigh the options"}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning_content":" then answer"}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"First answer"}}]}`+"\n\n")
		} else {
			fmt.Fprint(w, `data: {"choices":[{"delta":{"reasoning":"second thought"}}]}`+"\n\n")
			fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"Second answer"}}]}`+"\n\n")
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer srv.Close()

	svc := reasoningService(t, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: srv.URL, ProviderID: "openai"},
		DefaultModel: "deepseek-reasoner",
	}, store)
	conv, err := svc.CreateConversation(ctx, "p1", "Reasoning", "chat")
	if err != nil {
		t.Fatal(err)
	}
	var first []domain.RunEvent
	for _, text := range []string{"q1", "q2"} {
		h, err := svc.StartRun(ctx, domain.StartRunRequest{ConversationID: conv.ID, Text: text})
		if err != nil {
			t.Fatal(err)
		}
		events := drain(t, h)
		if text == "q1" {
			first = events
		}
	}
	if got := reasoningText(first); got != "weigh the options then answer" {
		t.Fatalf("live reasoning = %q", got)
	}
	if got := coalescedText(first); strings.Contains(got, "weigh the options") || !strings.Contains(got, "First answer") {
		t.Fatalf("reasoning polluted the answer stream: %q", got)
	}
	// The trace is display-only: a later request must not replay it as text.
	if strings.Contains(string(bodies[1]), "weigh the options") {
		t.Fatalf("reasoning leaked into the next request: %s", bodies[1])
	}

	detail, err := desktop.NewService(svc).GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(detail.Messages) != 4 {
		t.Fatalf("read model messages = %d, want prompt+answer pairs", len(detail.Messages))
	}
	want := []string{"weigh the options then answer", "second thought"}
	for i, answer := range []int{1, 3} {
		msg := detail.Messages[answer]
		if msg.Reasoning != want[i] {
			t.Fatalf("reloaded reasoning[%d] = %q, want %q", i, msg.Reasoning, want[i])
		}
		if strings.Contains(msg.Text, want[i]) {
			t.Fatalf("reasoning polluted the answer prose: %q", msg.Text)
		}
	}

	canonical, err := store.ListMessages(ctx, conv.ID, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range canonical {
		for _, part := range m.Content {
			if part.Type == "reasoning" && len(part.Raw) > 0 {
				t.Fatalf("reasoning part carries a replayable raw block: %s", part.Raw)
			}
		}
	}
}

// anthropicThinkingToolSSE plays one turn with a thinking block, its signature,
// and a tool call, so reasoning must survive the tool pair (ticket #146).
func anthropicThinkingToolSSE(thinking, signature, text, callID, name, input string) string {
	return fmt.Sprintf(strings.Join([]string{
		`event: message_start`,
		`data: {"type":"message_start","message":{"usage":{"input_tokens":9,"output_tokens":0},"content":[]}}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":%q}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":%q}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":0}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":%q}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":1}`,
		``,
		`event: content_block_start`,
		`data: {"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":%q,"name":%q,"input":{}}}`,
		``,
		`event: content_block_delta`,
		`data: {"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":%q}}`,
		``,
		`event: content_block_stop`,
		`data: {"type":"content_block_stop","index":2}`,
		``,
		`event: message_delta`,
		`data: {"type":"message_delta","usage":{"output_tokens":5}}`,
		``,
		`event: message_stop`,
		`data: {"type":"message_stop"}`,
		``,
	}, "\n")+"\n", thinking, signature, text, callID, name, input)
}

// Seam 1: Anthropic thinking deltas stream live and survive a multi-turn tool
// loop; the assembled raw thinking block stays replayable for the same provider
// while a provider switch drops the trace from the new request.
func TestSeam1AnthropicThinkingTraceAcrossToolTurns(t *testing.T) {
	ctx := context.Background()
	store := openReasoningStore(t)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	var calls atomic.Int32
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			fmt.Fprint(w, anthropicThinkingToolSSE(
				"need the calculator", "sig-tool", "Let me compute. ",
				"tu-1", "calculator", `{"expression":"(2+3)*4"}`))
			return
		}
		fmt.Fprint(w, anthropicStreamWithBlocks(`[{"type":"text","text":"The answer is 20."}]`,
			`{"input_tokens":11,"output_tokens":3,"cache_creation_input_tokens":0,"cache_read_input_tokens":2}`, "The answer is 20."))
	}))
	defer srv.Close()

	svc := reasoningService(t, appsvc.Config{
		Provider:       anthropic.Adapter{BaseURL: srv.URL, ProviderID: "anthropic"},
		DefaultModel:   "claude-thinking",
		CoalesceSize:   8,
		EnableTools:    true,
		ArtifactsDir:   t.TempDir(),
		ToolOutputCap:  512,
	}, store)
	conv, err := svc.CreateConversation(ctx, "p1", "Thinking tools", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h, err := svc.StartRun(ctx, domain.StartRunRequest{ConversationID: conv.ID, Text: "compute for me"})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	if got := reasoningText(events); got != "need the calculator" {
		t.Fatalf("live reasoning = %q", got)
	}
	if got := coalescedText(events); strings.Contains(got, "need the calculator") || !strings.Contains(got, "The answer is 20.") {
		t.Fatalf("reasoning polluted the answer stream: %q", got)
	}

	detail, err := desktop.NewService(svc).GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	var answer *desktop.MessageDTO
	for i := range detail.Messages {
		if detail.Messages[i].Role == "assistant" {
			answer = &detail.Messages[i]
		}
	}
	if answer == nil || answer.Reasoning != "need the calculator" {
		t.Fatalf("reloaded answer = %+v", answer)
	}
	if !strings.Contains(answer.Text, "The answer is 20.") {
		t.Fatalf("answer text = %q", answer.Text)
	}

	// A provider switch rebuilds active context: the reasoning trace must not
	// become plain text on the [OI]-compatible wire request.
	openaiBodies := make(chan []byte, 1)
	openSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		select {
		case openaiBodies <- body:
		default:
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"switched"}}]}`+"\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer openSrv.Close()
	switched := reasoningService(t, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: openSrv.URL, ProviderID: "openai"},
		DefaultModel: "gpt-new",
	}, store)
	h, err = switched.StartRun(ctx, domain.StartRunRequest{ConversationID: conv.ID, Text: "next"})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h)
	switchedBody := <-openaiBodies
	for _, banned := range []string{"need the calculator", "sig-tool", `"type":"thinking"`} {
		if strings.Contains(string(switchedBody), banned) {
			t.Fatalf("foreign thinking block %q leaked after provider switch: %s", banned, switchedBody)
		}
	}
	if !strings.Contains(string(switchedBody), "The answer is 20.") {
		t.Fatalf("provider switch dropped canonical text: %s", switchedBody)
	}
}
