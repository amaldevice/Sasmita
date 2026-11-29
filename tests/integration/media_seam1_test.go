package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func writeSeamPNG(t *testing.T, path string) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 6, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 6; x++ {
			img.Set(x, y, color.RGBA{R: uint8(30 + x), G: uint8(40 + y), A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// Seam 1: a user attaches an image, the provider sees a deterministic base64
// data URL, and turn 2 reproduces turn 1's bytes exactly. Canonical history
// keeps only the media ID, so it survives a restart without storing the bytes.
func TestSeam1ImageInputGoldenPrefixAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "sasmita.db")
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	conv := &domain.Conversation{ID: "conv-image", Title: "Photo", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	original := writeSeamPNG(t, filepath.Join(dir, "whiteboard.png"))
	item, err := mediaStore.Import(ctx, filepath.Join(dir, "whiteboard.png"), conv.ID)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		turn := len(bodies) - 1
		mu.Unlock()
		answer := "I see a board."
		if turn > 0 {
			answer = "Follow-up answer."
		}
		writeSSE(w, answer)
	}))
	defer srv.Close()

	adapter := openai.Adapter{BaseURL: srv.URL, ProviderID: "openai"}
	svc := appsvc.New(store, appsvc.Config{
		Provider: adapter, Media: mediaStore,
		DefaultModel: "gpt-test", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	h1, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "what is this?", ModelRef: "gpt-test",
		ModeID: "chat", MediaIDs: []string{item.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	events1 := drain(t, h1)
	if events1[len(events1)-1].Type != domain.EventRunCompleted {
		t.Fatalf("turn 1 terminal event = %q", events1[len(events1)-1].Type)
	}

	mu.Lock()
	first := append([]byte(nil), bodies[0]...)
	mu.Unlock()
	wantDataURL := "data:" + item.MIME + ";base64," + base64.StdEncoding.EncodeToString(original)
	if !bytes.Contains(first, []byte(wantDataURL)) {
		t.Fatalf("provider request did not carry the stored image bytes:\n%s", first)
	}
	if !strings.Contains(string(first), "what is this?") {
		t.Fatalf("provider request lost the text part:\n%s", first)
	}

	// The canonical user message references media by ID, never by base64.
	msgs, err := store.ListMessages(ctx, conv.ID, 100)
	if err != nil || len(msgs) < 2 {
		t.Fatalf("messages after turn 1 = %+v (err %v)", msgs, err)
	}
	foundImagePart := false
	for _, part := range msgs[0].Content {
		if part.Type == "image" && part.MediaID == item.ID {
			foundImagePart = true
		}
	}
	if !foundImagePart {
		t.Fatalf("canonical history lost the image part: %+v", msgs[0].Content)
	}
	if bytes.Contains([]byte(mustJSON(t, msgs[0].Content)), []byte("base64")) {
		t.Fatal("canonical history must not contain image bytes")
	}

	h2, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "and now?", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events2 := drain(t, h2)
	if events2[len(events2)-1].Type != domain.EventRunCompleted {
		t.Fatalf("turn 2 terminal event = %q", events2[len(events2)-1].Type)
	}
	mu.Lock()
	second := append([]byte(nil), bodies[1]...)
	mu.Unlock()
	stable := func(b []byte) []byte { return b[:len(b)-2] }
	if !bytes.HasPrefix(stable(second), stable(first)) {
		t.Fatalf("golden prefix broken with an image in turn 1\nturn 1: %s\nturn 2: %s", first, second)
	}
	if !bytes.Contains(second, []byte(wantDataURL)) {
		t.Fatalf("turn 2 did not replay the image data URL:\n%s", second)
	}

	// Restart: a fresh service reads the media reference and exposes a preview
	// URL, so the bubble renders without any base64 crossing IPC.
	db2, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	store2 := repositories.New(db2)
	svc2 := appsvc.New(store2, appsvc.Config{
		Provider: adapter, Media: media.NewStore(filepath.Join(dir, "media"), store2),
		DefaultModel: "gpt-test", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	detail, err := desktop.NewService(svc2).GetConversation(ctx, conv.ID)
	if err != nil || len(detail.Messages) < 3 {
		t.Fatalf("conversation after restart = %+v (err %v)", detail, err)
	}
	if len(detail.Messages[0].Media) != 1 || detail.Messages[0].Media[0].PreviewURL != "media://"+item.ID {
		t.Fatalf("message media DTO after restart = %+v", detail.Messages[0].Media)
	}
	if bytes.Contains(mustJSON(t, detail), []byte("base64")) {
		t.Fatal("message DTO carried image bytes instead of an opaque preview URL")
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
