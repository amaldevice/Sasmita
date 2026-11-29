package integration_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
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
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// seamWAV is a three-second, 8 kHz mono PCM clip. Duration comes from the
// data/fmt chunks, not from decoding or transcoding the audio.
func seamWAV(t *testing.T) []byte {
	t.Helper()
	const rate = 8000
	const size = rate * 3
	var buf bytes.Buffer
	buf.WriteString("RIFF")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(36+size))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(&buf, binary.LittleEndian, uint16(8))
	buf.WriteString("data")
	_ = binary.Write(&buf, binary.LittleEndian, uint32(size))
	buf.Write(make([]byte, size))
	return buf.Bytes()
}

// Seam 1: a voice memo is imported with its duration, sent to the provider as
// base64 input_audio, referenced by ID in canonical history, and rendered from
// the app-owned media route after a restart. No bytes cross SQLite or IPC.
func TestSeam1AudioInputWireDurationAndRestart(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sasmita.db")
	db, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	conv := &domain.Conversation{ID: "conv-audio", Title: "Voice memo", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	original := seamWAV(t)
	path := filepath.Join(dir, "voice.wav")
	if err := os.WriteFile(path, original, 0o600); err != nil {
		t.Fatal(err)
	}
	item, err := mediaStore.Import(ctx, path, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(item.DurationSeconds-3) > 0.02 {
		t.Fatalf("imported duration = %v, want 3 seconds", item.DurationSeconds)
	}

	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		turn := len(bodies) - 1
		mu.Unlock()
		answer := "I heard the memo."
		if turn > 0 {
			answer = "Follow-up answer."
		}
		writeSSE(w, answer)
	}))
	defer srv.Close()

	svc := appsvc.New(store, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: srv.URL, ProviderID: "openai"},
		Media:        mediaStore,
		DefaultModel: "gpt-audio", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	svc.SetConfiguredModelCapabilities(map[string]model.ModelCapabilities{
		"gpt-audio": {AudioInput: model.CapabilitySupported},
	})
	h1, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "Ringkas rekaman ini", ModelRef: "gpt-audio",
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
	wantPart := `{"type":"input_audio","input_audio":{"data":"` + base64.StdEncoding.EncodeToString(original) + `","format":"wav"}}`
	if !bytes.Contains(first, []byte(wantPart)) {
		t.Fatalf("provider request did not carry the exact input_audio part:\n%s", first)
	}
	if !strings.Contains(string(first), "Ringkas rekaman ini") {
		t.Fatalf("provider request lost the text part:\n%s", first)
	}

	// Canonical history keeps only the media reference and its duration.
	msgs, err := store.ListMessages(ctx, conv.ID, 100)
	if err != nil || len(msgs) < 2 {
		t.Fatalf("messages after turn 1 = %+v (err %v)", msgs, err)
	}
	found := false
	for _, part := range msgs[0].Content {
		if part.Type == "audio" && part.MediaID == item.ID && math.Abs(part.DurationSeconds-3) > 0.02 {
			t.Fatalf("canonical audio part = %+v", part)
		}
		if part.Type == "audio" && part.MediaID == item.ID {
			found = true
		}
	}
	if !found {
		t.Fatalf("canonical history lost the audio part: %+v", msgs[0].Content)
	}
	if bytes.Contains(mustJSON(t, msgs[0].Content), []byte("base64")) {
		t.Fatal("canonical history must not contain audio bytes")
	}

	h2, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "and now?", ModelRef: "gpt-audio", ModeID: "chat",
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
		t.Fatalf("golden prefix broken with audio\nturn 1: %s\nturn 2: %s", first, second)
	}
	if !bytes.Contains(second, []byte(wantPart)) {
		t.Fatalf("turn 2 did not replay the audio part:\n%s", second)
	}

	// Restart: the bubble gets a media:// URL, MIME, size and duration; the
	// route still serves the original bytes with no base64 in the DTO.
	db2, err := sqlite.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	store2 := repositories.New(db2)
	svc2 := appsvc.New(store2, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: srv.URL, ProviderID: "openai"},
		Media:        media.NewStore(filepath.Join(dir, "media"), store2),
		DefaultModel: "gpt-audio", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	detail, err := desktop.NewService(svc2).GetConversation(ctx, conv.ID)
	if err != nil || len(detail.Messages) < 3 {
		t.Fatalf("conversation after restart = %+v (err %v)", detail, err)
	}
	if len(detail.Messages[0].Media) != 1 {
		t.Fatalf("message media DTO after restart = %+v", detail.Messages[0].Media)
	}
	dto := detail.Messages[0].Media[0]
	if dto.Kind != "audio" || dto.PreviewURL != "media://"+item.ID || dto.MIME != "audio/wav" ||
		math.Abs(dto.DurationSeconds-3) > 0.02 || dto.Size != int64(len(original)) {
		t.Fatalf("audio DTO after restart = %+v", dto)
	}
	if bytes.Contains(mustJSON(t, detail), []byte("base64")) {
		t.Fatal("message DTO carried audio bytes instead of an opaque media route")
	}
	rec := httptest.NewRecorder()
	media.NewHandler(media.NewStore(filepath.Join(dir, "media"), store2)).ServeHTTP(
		rec, httptest.NewRequest(http.MethodGet, dto.PreviewURL+"/", nil))
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), original) {
		t.Fatalf("media route after restart = %d, %d bytes", rec.Code, rec.Body.Len())
	}
	if got := rec.Header().Get("Content-Type"); got != "audio/wav" {
		t.Fatalf("media route Content-Type = %q, want audio/wav", got)
	}
}

// Seam 1: every Anthropic-compatible model reports audio input as unsupported
// through its own /models metadata; feeding that metadata into the send gate
// refuses the clip before any provider request or persisted run.
func TestSeam1AnthropicCompatibleModelRefusesAudio(t *testing.T) {
	ctx := context.Background()
	modelsSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"data":[{"id":"claude-audio","context_window":200000}]}`)
	}))
	defer modelsSrv.Close()
	infos, err := anthropic.Adapter{BaseURL: modelsSrv.URL, ProviderID: "anthropic"}.ListModels(ctx)
	if err != nil || len(infos) != 1 {
		t.Fatalf("ListModels = %+v (err %v)", infos, err)
	}
	if infos[0].Capabilities.AudioInput != model.CapabilityUnsupported {
		t.Fatalf("Anthropic-compatible audio input = %q, want unsupported", infos[0].Capabilities.AudioInput)
	}

	dir := t.TempDir()
	db, err := sqlite.Open(filepath.Join(dir, "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	conv := &domain.Conversation{ID: "conv-anthropic-audio", Title: "Gate", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	item := &domain.MediaItem{
		ID: "audio-gate-item", Hash: "audio-gate-hash", Kind: "audio", MIME: "audio/mpeg",
		Size: 64, DurationSeconds: 3, Name: "memo.mp3", ConversationID: conv.ID, CreatedAt: now,
	}
	if err := store.CreateMediaItem(ctx, item); err != nil {
		t.Fatal(err)
	}

	var requests atomic.Int32
	chatSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		writeSSE(w, "the provider must not be called by a refused send")
	}))
	defer chatSrv.Close()
	svc := appsvc.New(store, appsvc.Config{
		Provider:     anthropic.Adapter{BaseURL: chatSrv.URL, ProviderID: "anthropic"},
		Media:        media.NewStore(filepath.Join(dir, "media"), store),
		DefaultModel: infos[0].ID, CoalesceSize: 8, NewID: newIDGenerator(),
	})
	discovered := map[string]model.ModelCapabilities{}
	for _, info := range infos {
		discovered[info.ID] = info.Capabilities
	}
	svc.SetDiscoveredModelCapabilities(discovered)
	_, err = svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "transcribe this", ModelRef: infos[0].ID,
		ModeID: "chat", MediaIDs: []string{item.ID},
	})
	if !errors.Is(err, domain.ErrUnsupportedMedia) {
		t.Fatalf("StartRun error = %v, want the typed unsupported-media refusal", err)
	}
	if !strings.Contains(err.Error(), "modalities=audio") {
		t.Fatalf("refusal = %q, want the audio modality", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("provider received %d requests before a refused send", requests.Load())
	}
	msgs, err := store.ListMessages(ctx, conv.ID, 100)
	if err != nil || len(msgs) != 0 {
		t.Fatalf("canonical messages after refusal = %+v (err %v)", msgs, err)
	}
}
