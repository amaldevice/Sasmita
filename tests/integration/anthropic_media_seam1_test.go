package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// textOnlyProvider is a target that declares a foreign wire kind: it cannot
// carry media, so the active context must stand in with a text note.
type textOnlyProvider struct {
	mu       sync.Mutex
	requests []model.StreamRequest
}

func (p *textOnlyProvider) Name() string         { return "text-only" }
func (p *textOnlyProvider) ProviderKind() string { return "text-only" }
func (p *textOnlyProvider) record(req model.StreamRequest) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
}

func (p *textOnlyProvider) Stream(_ context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.record(req)
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "plain answer"})
	return nil
}

func base64Of(b []byte) string { return base64.StdEncoding.EncodeToString(b) }

func seamImageConversation(t *testing.T) (*repositories.Store, *domain.Conversation, *media.Store, []byte, string) {
	t.Helper()
	ctx := context.Background()
	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	conv := &domain.Conversation{
		ID: "conv-media-switch", Title: "Board", ActiveModeID: "chat",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	path := filepath.Join(dir, "whiteboard.png")
	original := writeSeamPNG(t, path)
	item, err := mediaStore.Import(ctx, path, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	return store, conv, mediaStore, original, item.ID
}

func assertCanonicalImageAndPreview(t *testing.T, store *repositories.Store, convID, mediaID string) {
	t.Helper()
	ctx := context.Background()
	msgs, err := store.ListMessages(ctx, convID, 100)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, m := range msgs {
		for _, part := range m.Content {
			if part.Type == "image" && part.MediaID == mediaID {
				found = true
			}
		}
	}
	if !found || bytes.Contains(mustJSON(t, msgs), []byte("base64")) {
		t.Fatalf("canonical history lost the image or gained bytes: %s", mustJSON(t, msgs))
	}
	detail, err := desktop.NewService(appsvc.New(store, appsvc.Config{
		DefaultModel: "gpt-test", NewID: newIDGenerator(),
	})).GetConversation(ctx, convID)
	if err != nil {
		t.Fatal(err)
	}
	preview := ""
	for _, m := range detail.Messages {
		for _, item := range m.Media {
			if item.ID == mediaID {
				preview = item.PreviewURL
			}
		}
	}
	if preview != "media://"+mediaID {
		t.Fatalf("UI lost the media preview: %+v", detail.Messages)
	}
}

// Seam 1: an image crossing from an OpenAI-compatible provider to an
// Anthropic-compatible one is re-encoded from stored bytes as a base64 image
// source block; switching on to a target that cannot carry media yields a
// one-line placeholder. Neither rewrite touches canonical history or the UI.
func TestSeam1ProviderSwitchWithImageInHistory(t *testing.T) {
	ctx := context.Background()
	store, conv, mediaStore, original, mediaID := seamImageConversation(t)

	var mu sync.Mutex
	var openaiBodies, anthropicBodies [][]byte
	openAIServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		openaiBodies = append(openaiBodies, body)
		mu.Unlock()
		writeSSE(w, "I see a board.")
	}))
	defer openAIServer.Close()
	anthropicServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		anthropicBodies = append(anthropicBodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, anthropicStreamWithBlocks(`[{"type":"text","text":"still a board"}]`,
			`{"input_tokens":9,"output_tokens":2}`, "still a board"))
	}))
	defer anthropicServer.Close()

	from := appsvc.New(store, appsvc.Config{
		Provider: openai.Adapter{BaseURL: openAIServer.URL, ProviderID: "openai"},
		Media:    mediaStore, DefaultModel: "gpt-test", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	h1, err := from.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "what is this?", ModelRef: "gpt-test",
		ModeID: "chat", MediaIDs: []string{mediaID},
	})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h1)
	wantDataURL := "data:image/png;base64," + base64Of(original)
	mu.Lock()
	first := append([]byte(nil), openaiBodies[0]...)
	mu.Unlock()
	if !bytes.Contains(first, []byte(wantDataURL)) {
		t.Fatalf("first provider did not see the image: %s", first)
	}

	to := appsvc.New(store, appsvc.Config{
		Provider: anthropic.Adapter{BaseURL: anthropicServer.URL, ProviderID: "anthropic"},
		Media:    mediaStore, DefaultModel: "claude-test", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	h2, err := to.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "describe it again", ModelRef: "claude-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h2)
	mu.Lock()
	second := append([]byte(nil), anthropicBodies[0]...)
	mu.Unlock()
	wantBlock := `{"type":"image","source":{"type":"base64","media_type":"image/png","data":"` + base64Of(original) + `"}}`
	if !bytes.Contains(second, []byte(wantBlock)) {
		t.Fatalf("Anthropic request did not carry a base64 image source block: %s", second)
	}
	if !bytes.Contains(second, []byte("what is this?")) || !bytes.Contains(second, []byte("describe it again")) {
		t.Fatalf("provider switch lost canonical text: %s", second)
	}

	textOnly := &textOnlyProvider{}
	plain := appsvc.New(store, appsvc.Config{
		Provider: answerProvider{answer: "unused"}, Media: mediaStore,
		DefaultModel: "gpt-test", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	plain.SetProviderResolver(func(context.Context, string) (model.ModelProvider, error) {
		return textOnly, nil
	})
	h3, err := plain.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "one more", ProviderID: "text-only", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h3)
	textOnly.mu.Lock()
	requests := append([]model.StreamRequest(nil), textOnly.requests...)
	textOnly.mu.Unlock()
	if len(requests) != 1 {
		t.Fatalf("text-only provider received %d requests, want 1", len(requests))
	}
	wire, err := json.Marshal(requests[0].Messages)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(wire, []byte("[image: whiteboard.png] (not supported by this model)")) {
		t.Fatalf("text-only target did not see the placeholder: %s", wire)
	}
	if bytes.Contains(wire, []byte("mediaId")) || bytes.Contains(wire, []byte(base64Of(original))) {
		t.Fatalf("unusable media leaked to the text-only target: %s", wire)
	}
	assertCanonicalImageAndPreview(t, store, conv.ID, mediaID)
}

// Seam 1: compacting older turns replaces the folded image with one line in
// the summary. The next request has the note instead of the old image bytes,
// while canonical history and the UI bubble still hold the media.
func TestSeam1CompactionWithImageInHistory(t *testing.T) {
	ctx := context.Background()
	store, conv, mediaStore, original, mediaID := seamImageConversation(t)

	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if isSummaryBody(body) {
			fmt.Fprint(w, anthropicStreamWithBlocks(`[]`,
				`{"input_tokens":11,"output_tokens":2,"cache_read_input_tokens":8,"cache_creation_input_tokens":0}`,
				`{"goal":["Describe the board"]}`))
			return
		}
		fmt.Fprint(w, anthropicStreamWithBlocks(`[{"type":"text","text":"answer"}]`,
			`{"input_tokens":15,"output_tokens":3,"cache_read_input_tokens":10,"cache_creation_input_tokens":0}`, "answer"))
	}))
	defer srv.Close()

	svc := appsvc.New(store, appsvc.Config{
		Provider: anthropic.Adapter{BaseURL: srv.URL, ProviderID: "anthropic"},
		Media:    mediaStore, DefaultModel: "claude-test", CoalesceSize: 8,
		NewID: newIDGenerator(), KeepUserTurns: 1,
	})
	for i, req := range []domain.StartRunRequest{
		{ConversationID: conv.ID, Text: "what is this?", ModelRef: "claude-test", ModeID: "chat", MediaIDs: []string{mediaID}},
		{ConversationID: conv.ID, Text: "follow up", ModelRef: "claude-test", ModeID: "chat"},
	} {
		h, err := svc.StartRun(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if events := drain(t, h); events[len(events)-1].Type != domain.EventRunCompleted {
			t.Fatalf("turn %d terminal event = %q", i+1, events[len(events)-1].Type)
		}
	}
	record, err := svc.CompactConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(record.Summary, "[image: whiteboard.png]") {
		t.Fatalf("compaction record lost the folded media: %q", record.Summary)
	}

	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "after compaction", ModelRef: "claude-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h)
	mu.Lock()
	defer mu.Unlock()
	var after [][]byte
	for _, body := range bodies {
		if !isSummaryBody(body) {
			after = append(after, body)
		}
	}
	if len(after) != 3 {
		t.Fatalf("provider received %d non-summary requests, want 3", len(after))
	}
	last := after[2]
	if !bytes.Contains(last, []byte("compaction summary")) || !bytes.Contains(last, []byte("[image: whiteboard.png]")) {
		t.Fatalf("post-compaction request lost the folded media note: %s", last)
	}
	if bytes.Contains(last, []byte(base64Of(original))) {
		t.Fatalf("folded image bytes leaked into the post-compaction request: %s", last)
	}
	assertCanonicalImageAndPreview(t, store, conv.ID, mediaID)
}
