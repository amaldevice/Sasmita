package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam 1: an OpenAI-compatible endpoint answers HTTP 200 and then reports the
// failure as an error object inside the SSE stream. The run must fail with the
// provider's message instead of completing with an empty assistant turn.
func TestSeam1OpenAIStreamErrorFailsRun(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(t.TempDir() + "/sasmita.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, `data: {"choices":[{"delta":{"content":"partial"}}]}`+"\n\n")
		fmt.Fprint(w, `data: {"error":{"message":"upstream rate limit exceeded"}}`+"\n\n")
	}))
	defer srv.Close()

	svc := appsvc.New(store, appsvc.Config{
		Provider:     openai.Adapter{BaseURL: srv.URL, ProviderID: "openai"},
		DefaultModel: "gpt-test", NewID: newIDGenerator(),
	})
	conv, err := svc.CreateConversation(ctx, "p1", "stream error", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "hi", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	for _, ev := range events {
		if ev.Type == domain.EventRunCompleted {
			t.Fatalf("run completed despite the stream error: %+v", events)
		}
	}
	last := events[len(events)-1]
	if last.Type != domain.EventRunFailed {
		t.Fatalf("terminal event = %q, want %q", last.Type, domain.EventRunFailed)
	}
	var payload domain.ErrorPayload
	if err := json.Unmarshal(last.Payload, &payload); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(payload.Message, "upstream rate limit exceeded") {
		t.Fatalf("failure message = %q, want the provider message", payload.Message)
	}
	run, err := store.GetRun(ctx, h.RunID)
	if err != nil || run.Status != domain.RunFailed {
		t.Fatalf("run = %+v (err %v), want status %q", run, err, domain.RunFailed)
	}
}
