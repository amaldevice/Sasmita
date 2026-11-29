package integration_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func sendGateMedia(t *testing.T, store *repositories.Store, id, kind, mime, convID string) {
	t.Helper()
	item := &domain.MediaItem{
		ID: id, Hash: id, Kind: kind, MIME: mime, Name: id + ".bin",
		Size: 8, ConversationID: convID, CreatedAt: time.Now().UTC(),
	}
	if err := store.CreateMediaItem(context.Background(), item); err != nil {
		t.Fatal(err)
	}
}

func newSendGateService(t *testing.T, srvURL string, configured map[string]model.ModelCapabilities) (*appsvc.Service, string, *repositories.Store) {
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
	conv := &domain.Conversation{ID: "conv-gate", Title: "Gate", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now}
	if err := store.CreateConversation(context.Background(), conv); err != nil {
		t.Fatal(err)
	}
	svc := appsvc.New(store, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: srvURL, ProviderID: "openai"},
		Media:        media.NewStore(filepath.Join(dir, "media"), store),
		DefaultModel: "model-no-audio", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	if configured != nil {
		svc.SetConfiguredModelCapabilities(configured)
	}
	return svc, conv.ID, store
}

func sendGateProvider(t *testing.T, requests *atomic.Int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		_, _ = io.Copy(io.Discard, r.Body)
		writeSSE(w, "the provider must not be called by a refused send")
	}))
}

// Seam 1: an attached audio clip that the selected model cannot read refuses
// the run with a typed error. No provider request happens and neither the run
// nor the optimistic user turn is stored.
func TestSeam1SendGateRefusesUnsupportedAudioBeforeProviderRequest(t *testing.T) {
	ctx := context.Background()
	var requests atomic.Int32
	srv := sendGateProvider(t, &requests)
	defer srv.Close()

	caps := map[string]model.ModelCapabilities{
		"model-no-audio": {
			Vision: model.CapabilitySupported, AudioInput: model.CapabilityUnsupported,
			VideoInput: model.CapabilitySupported,
		},
	}
	svc, convID, store := newSendGateService(t, srv.URL, caps)
	sendGateMedia(t, store, "audio-item", "audio", "audio/mpeg", convID)

	_, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "Ringkas rekaman ini", ModelRef: "model-no-audio",
		ModeID: "chat", MediaIDs: []string{"audio-item"},
	})
	if !errors.Is(err, domain.ErrUnsupportedMedia) {
		t.Fatalf("StartRun error = %v, want the typed unsupported-media refusal", err)
	}
	if !strings.Contains(err.Error(), "modalities=audio") {
		t.Fatalf("refusal = %q, want the audio modality in the typed error", err)
	}
	if requests.Load() != 0 {
		t.Fatalf("provider received %d requests before a refused send", requests.Load())
	}
	if msgs, err := store.ListMessages(ctx, convID, 100); err != nil || len(msgs) != 0 {
		t.Fatalf("canonical messages after refusal = %+v (err %v)", msgs, err)
	}
	if runs, err := store.ListRuns(ctx, convID); err != nil || len(runs) != 0 {
		t.Fatalf("runs after refusal = %+v (err %v)", runs, err)
	}
}

// Seam 1: configured capabilities win over live provider metadata, a supported
// modality proceeds, and an unknown modality is not a refusal.
func TestSeam1SendGateConfiguredWinsAndSupportedOrUnknownProceed(t *testing.T) {
	ctx := context.Background()
	var requests atomic.Int32
	srv := sendGateProvider(t, &requests)
	defer srv.Close()

	caps := map[string]model.ModelCapabilities{
		"model-no-audio":   {AudioInput: model.CapabilityUnsupported},
		"model-with-audio": {AudioInput: model.CapabilitySupported},
		"model-unknown":    {},
	}
	svc, convID, store := newSendGateService(t, srv.URL, caps)
	sendGateMedia(t, store, "audio-item", "audio", "audio/mpeg", convID)

	// Live metadata must not override a value declared in the JSON config.
	svc.SetDiscoveredModelCapabilities(map[string]model.ModelCapabilities{
		"model-no-audio": {AudioInput: model.CapabilitySupported},
	})
	_, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "transcribe", ModelRef: "model-no-audio",
		ModeID: "chat", MediaIDs: []string{"audio-item"},
	})
	if !errors.Is(err, domain.ErrUnsupportedMedia) {
		t.Fatalf("StartRun error = %v, want configured refusal to win over live metadata", err)
	}

	for _, modelRef := range []string{"model-with-audio", "model-unknown"} {
		h, err := svc.StartRun(ctx, domain.StartRunRequest{
			ConversationID: convID, Text: "transcribe", ModelRef: modelRef,
			ModeID: "chat", MediaIDs: []string{"audio-item"},
		})
		if err != nil {
			t.Fatalf("StartRun(%s) = %v, want supported/unknown to proceed", modelRef, err)
		}
		events := drain(t, h)
		if events[len(events)-1].Type != domain.EventRunCompleted {
			t.Fatalf("%s terminal event = %q", modelRef, events[len(events)-1].Type)
		}
	}
	if requests.Load() != 2 {
		t.Fatalf("provider received %d requests, want 2 (refusal made none)", requests.Load())
	}
}

// Seam 1: one refusal names every unsupported modality, while a supported
// image in the same message never blocks or appears in the error.
func TestSeam1SendGateNamesEveryUnsupportedModality(t *testing.T) {
	ctx := context.Background()
	var requests atomic.Int32
	srv := sendGateProvider(t, &requests)
	defer srv.Close()

	caps := map[string]model.ModelCapabilities{
		"model-images": {
			Vision: model.CapabilitySupported, AudioInput: model.CapabilityUnsupported,
			VideoInput: model.CapabilityUnsupported,
		},
	}
	svc, convID, store := newSendGateService(t, srv.URL, caps)
	sendGateMedia(t, store, "image-item", "image", "image/png", convID)
	sendGateMedia(t, store, "audio-item", "audio", "audio/mpeg", convID)
	sendGateMedia(t, store, "video-item", "video", "video/mp4", convID)

	_, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "compare these", ModelRef: "model-images",
		ModeID: "chat", MediaIDs: []string{"image-item", "audio-item", "video-item"},
	})
	if !errors.Is(err, domain.ErrUnsupportedMedia) {
		t.Fatalf("StartRun error = %v, want the typed unsupported-media refusal", err)
	}
	parts := strings.SplitN(err.Error(), "modalities=", 2)
	if len(parts) != 2 {
		t.Fatalf("refusal = %q, want a modality list", err)
	}
	for _, want := range []string{"audio", "video"} {
		if !strings.Contains(parts[1], want) {
			t.Fatalf("refusal modalities = %q, want %q", parts[1], want)
		}
	}
	if strings.Contains(parts[1], "image") {
		t.Fatalf("refusal modalities = %q, supported image must not be listed", parts[1])
	}
	if requests.Load() != 0 {
		t.Fatalf("provider received %d requests before a refused send", requests.Load())
	}
}
