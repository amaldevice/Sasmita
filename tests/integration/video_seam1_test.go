package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func seamMP4(timescale, duration uint32) []byte {
	mvhd := make([]byte, 20)
	binary.BigEndian.PutUint32(mvhd[12:16], timescale)
	binary.BigEndian.PutUint32(mvhd[16:20], duration)
	box := func(kind string, payload []byte) []byte {
		out := make([]byte, 8+len(payload))
		binary.BigEndian.PutUint32(out[:4], uint32(len(out)))
		copy(out[4:8], kind)
		copy(out[8:], payload)
		return out
	}
	ftyp := box("ftyp", append([]byte("isom"), []byte{0, 0, 0, 0, 'i', 's', 'o', 'm'}...))
	return append(ftyp, box("moov", box("mvhd", mvhd))...)
}

type videoSeamService struct {
	svc            *appsvc.Service
	store          *repositories.Store
	mediaStore     *media.Store
	dir            string
	conversationID string
}

func newVideoSeamService(t *testing.T, srvURL string, caps map[string]model.ModelCapabilities) *videoSeamService {
	t.Helper()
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
	conv := &domain.Conversation{ID: "conv-video", Title: "Screen recording", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(context.Background(), conv); err != nil {
		t.Fatal(err)
	}
	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	svc := appsvc.New(store, appsvc.Config{
		Provider: openai.Adapter{BaseURL: srvURL, ProviderID: "openai"}, Media: mediaStore,
		DefaultModel: "model-video", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	if caps != nil {
		svc.SetConfiguredModelCapabilities(caps)
	}
	return &videoSeamService{
		svc: svc, store: store, mediaStore: mediaStore, dir: dir, conversationID: conv.ID,
	}
}

func (v *videoSeamService) importVideo(t *testing.T, name string, raw []byte) domain.MediaItem {
	t.Helper()
	path := filepath.Join(v.dir, name)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	item, err := v.mediaStore.ImportVideo(context.Background(), path, v.conversationID)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

// Seam 1: a picked recording travels as an opaque media ID in canonical
// history, while the provider receives a deterministic video_url data URL and
// the repository keeps the duration. Turn 2 extends the same golden prefix.
func TestSeam1VideoInputGoldenPrefixAndDuration(t *testing.T) {
	ctx := context.Background()
	raw := seamMP4(1000, 12345)
	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		writeSSE(w, "a screen recording")
	}))
	defer srv.Close()

	v := newVideoSeamService(t, srv.URL, map[string]model.ModelCapabilities{
		"model-video": {VideoInput: model.CapabilitySupported},
	})
	item := v.importVideo(t, "screen-recording.mp4", raw)
	seconds, err := v.store.GetMediaDuration(ctx, item.ID)
	if err != nil || math.Abs(seconds-12.345) > 0.001 {
		t.Fatalf("stored duration = %v (err %v), want 12.345", seconds, err)
	}

	h1, err := v.svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: v.conversationID, Text: "what happens?", ModelRef: "model-video",
		ModeID: "chat", MediaIDs: []string{item.ID},
	})
	if err != nil {
		t.Fatal(err)
	}
	if events := drain(t, h1); events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("turn 1 terminal event = %q", events[len(events)-1].Type)
	}
	mu.Lock()
	first := append([]byte(nil), bodies[0]...)
	mu.Unlock()
	wantURL := "data:" + item.MIME + ";base64," + base64.StdEncoding.EncodeToString(raw)
	if !bytes.Contains(first, []byte(`"type":"video_url"`)) || !bytes.Contains(first, []byte(wantURL)) {
		t.Fatalf("provider request did not carry a video_url data URL:\n%s", first)
	}

	msgs, err := v.store.ListMessages(ctx, v.conversationID, 100)
	if err != nil || len(msgs) < 2 {
		t.Fatalf("messages after turn 1 = %+v (err %v)", msgs, err)
	}
	found := false
	for _, part := range msgs[0].Content {
		if part.Type == "video" && part.MediaID == item.ID {
			found = true
			if math.Abs(part.DurationSeconds-12.345) > 0.001 {
				t.Fatalf("canonical duration = %v, want 12.345", part.DurationSeconds)
			}
		}
	}
	if !found {
		t.Fatalf("canonical history lost the video part: %+v", msgs[0].Content)
	}
	if bytes.Contains(mustJSON(t, msgs[0].Content), []byte("base64")) {
		t.Fatal("canonical history must not contain video bytes")
	}

	h2, err := v.svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: v.conversationID, Text: "and now?", ModelRef: "model-video", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	if events := drain(t, h2); events[len(events)-1].Type != domain.EventRunCompleted {
		t.Fatalf("turn 2 terminal event = %q", events[len(events)-1].Type)
	}
	mu.Lock()
	second := append([]byte(nil), bodies[1]...)
	mu.Unlock()
	stable := func(b []byte) []byte { return b[:len(b)-2] }
	if !bytes.HasPrefix(stable(second), stable(first)) {
		t.Fatalf("golden prefix broken with a video in turn 1\nturn 1: %s\nturn 2: %s", first, second)
	}
	if !bytes.Contains(second, []byte(wantURL)) {
		t.Fatalf("turn 2 did not replay the video data URL:\n%s", second)
	}

	// After a restart the bubble still has an opaque preview URL and duration.
	detail, err := desktop.NewService(v.svc).GetConversation(ctx, v.conversationID)
	if err != nil || len(detail.Messages[0].Media) != 1 {
		t.Fatalf("conversation DTO = %+v (err %v)", detail, err)
	}
	attachment := detail.Messages[0].Media[0]
	if attachment.Kind != "video" || attachment.PreviewURL != "media://"+item.ID {
		t.Fatalf("video attachment DTO = %+v", attachment)
	}
	if math.Abs(attachment.DurationSeconds-12.345) > 0.001 {
		t.Fatalf("DTO duration = %v, want 12.345", attachment.DurationSeconds)
	}
	if bytes.Contains(mustJSON(t, detail), []byte("base64")) {
		t.Fatal("conversation DTO carried video bytes instead of an opaque URL")
	}
}

// Seam 1: a model that reports no video input refuses the send. The refusal is
// typed, so the UI can offer a capable model, and nothing reaches the provider.
func TestSeam1SendGateRefusesVideoForModelWithoutVideoInput(t *testing.T) {
	ctx := context.Background()
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		writeSSE(w, "the provider must not be called")
	}))
	defer srv.Close()

	v := newVideoSeamService(t, srv.URL, map[string]model.ModelCapabilities{
		"model-video": {
			Vision: model.CapabilitySupported, AudioInput: model.CapabilitySupported,
			VideoInput: model.CapabilityUnsupported,
		},
	})
	item := v.importVideo(t, "screen.mp4", seamMP4(1000, 2000))
	_, err := v.svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: v.conversationID, Text: "ringkas", ModelRef: "model-video",
		ModeID: "chat", MediaIDs: []string{item.ID},
	})
	if !errors.Is(err, domain.ErrUnsupportedMedia) {
		t.Fatalf("StartRun error = %v, want the typed unsupported-media refusal", err)
	}
	if !strings.Contains(err.Error(), "modalities=video") {
		t.Fatalf("refusal = %q, want the video modality", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("provider received %d requests before a refused send", requests.Load())
	}
	msgs, err := v.store.ListMessages(ctx, v.conversationID, 100)
	if err != nil || len(msgs) != 0 {
		t.Fatalf("canonical messages after refusal = %+v (err %v)", msgs, err)
	}
}

func TestSeam1CanonicalVideoPartIsCanonicalJSON(t *testing.T) {
	item := domain.MediaItem{
		ID: "abc", Kind: "video", MIME: "video/webm", Name: "clip.webm",
		DurationSeconds: 12.345,
	}
	part := item.ContentPart()
	raw, err := json.Marshal(part)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"type":"video","mediaId":"abc","mime":"video/webm","name":"clip.webm","durationSeconds":12.345}`
	if string(raw) != want {
		t.Fatalf("canonical part = %s, want %s", raw, want)
	}
}
