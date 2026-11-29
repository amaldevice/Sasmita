package integration_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam 1: media leaving the Mac records the provider's egress label on the
// run; every loopback host stays silent so the notice keeps its meaning.
func TestSeam1EgressLabelOnlyForRemoteMedia(t *testing.T) {
	ctx := context.Background()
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
	conv := &domain.Conversation{
		ID: "conv-egress", Title: "Egress", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}
	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	imagePath := filepath.Join(dir, "board.png")
	writeSeamPNG(t, imagePath)
	item, err := mediaStore.Import(ctx, imagePath, conv.ID)
	if err != nil {
		t.Fatal(err)
	}

	// The profile URL below is the egress signal; a custom factory keeps the
	// actual request on the local fake server so the run can complete.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		writeSSE(w, "answer")
	}))
	defer srv.Close()
	serverURL := srv.URL
	providers := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{
		Secrets: &memorySecrets{values: map[string]string{}},
		NewAdapter: func(cfg adapters.Config) (model.ModelProvider, error) {
			return openai.Adapter{BaseURL: serverURL, ProviderID: cfg.ProviderID}, nil
		},
	})
	svc := appsvc.New(store, appsvc.Config{
		Provider: openai.Adapter{BaseURL: serverURL, ProviderID: "default"},
		Media:    mediaStore, DefaultModel: "gpt-test", CoalesceSize: 8, NewID: newIDGenerator(),
	})
	svc.SetProviderResolver(providers.AdapterFor)

	cases := []struct {
		name    string
		baseURL string
		media   bool
		want    string
	}{
		{name: "remote", baseURL: "https://api.remote.test/v1", media: true, want: "Cloud Vision"},
		{name: "loopback-ipv4", baseURL: "http://127.0.0.1:11434/v1", media: true},
		{name: "loopback-localhost", baseURL: "http://localhost:11434/v1", media: true},
		{name: "loopback-ipv6", baseURL: "http://[::1]:11434/v1", media: true},
		{name: "remote-without-media", baseURL: "https://api.remote.test/v1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			profile, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
				Kind: domain.ProviderOpenAICompatible, DisplayName: "Cloud Vision",
				BaseURL: tc.baseURL, APIKey: "k",
			})
			if err != nil {
				t.Fatal(err)
			}
			req := domain.StartRunRequest{
				ConversationID: conv.ID, Text: "what is this?", ModelRef: "gpt-test",
				ModeID: "chat", ProviderID: profile.ID,
			}
			if tc.media {
				req.MediaIDs = []string{item.ID}
			}
			handle, err := svc.StartRun(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			events := drain(t, handle)
			if last := events[len(events)-1].Type; last != domain.EventRunCompleted {
				t.Fatalf("terminal event = %q, want %q", last, domain.EventRunCompleted)
			}

			var streamed, persisted []domain.RunEvent
			for _, ev := range events {
				if ev.Type == domain.EventRunEgress {
					streamed = append(streamed, ev)
				}
			}
			stored, err := store.ListRunEvents(ctx, handle.RunID)
			if err != nil {
				t.Fatal(err)
			}
			for _, ev := range stored {
				if ev.Type == domain.EventRunEgress {
					persisted = append(persisted, ev)
				}
			}

			if tc.want == "" {
				if len(streamed) != 0 || len(persisted) != 0 {
					t.Fatalf("local/no-media run recorded egress: stream=%d stored=%d", len(streamed), len(persisted))
				}
				return
			}
			if len(streamed) != 1 || len(persisted) != 1 {
				t.Fatalf("egress event count: stream=%d stored=%d, want 1 each", len(streamed), len(persisted))
			}
			var payload domain.EgressPayload
			if err := json.Unmarshal(persisted[0].Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if payload.Version != domain.RunEventSchemaVersion {
				t.Fatalf("egress payload version = %d, want %d", payload.Version, domain.RunEventSchemaVersion)
			}
			if payload.Provider != tc.want {
				t.Fatalf("egress label = %q, want %q", payload.Provider, tc.want)
			}
		})
	}
}
