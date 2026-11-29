package integration_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// newLimitedSupportService builds the production tool wiring with a fake
// provider. The limited set is what the shell derives from provider config.
func newLimitedSupportService(t *testing.T, srvURL string, limited map[string]bool) (*appsvc.Service, string) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	svc := appsvc.New(store, appsvc.Config{
		Provider:             openai.Adapter{BaseURL: srvURL, ProviderID: "openai"},
		DefaultModel:         "gpt-test",
		NewID:                newIDGenerator(),
		EnableTools:          true,
		ArtifactsDir:         t.TempDir(),
		LimitedSupportModels: limited,
	})
	conv, err := svc.CreateConversation(ctx, "p1", "Limited support", "chat")
	if err != nil {
		t.Fatal(err)
	}
	return svc, conv.ID
}

// Seam 1: a model marked limited support loses the meta-tools and the
// visual-first instruction in its requests; an unmarked model keeps both.
// The assertion reads the exact bytes the fake provider received.
func TestSeam1LimitedSupportRemovesMetaToolsAndVisualFirst(t *testing.T) {
	ctx := context.Background()
	var mu sync.Mutex
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		bodies = append(bodies, body)
		mu.Unlock()
		writeSSE(w, "Jawaban singkat.")
	}))
	defer srv.Close()

	limited, limitedConv := newLimitedSupportService(t, srv.URL, map[string]bool{"gpt-lite": true})
	h, err := limited.StartRun(ctx, domain.StartRunRequest{
		ConversationID: limitedConv, Text: "Jelaskan transformer", ModelRef: "gpt-lite", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	var completed bool
	for _, ev := range events {
		if ev.Type == domain.EventRunCompleted {
			completed = true
		}
	}
	if !completed {
		t.Fatalf("limited run did not complete: %+v", events)
	}

	normal, normalConv := newLimitedSupportService(t, srv.URL, nil)
	h, err = normal.StartRun(ctx, domain.StartRunRequest{
		ConversationID: normalConv, Text: "Jelaskan transformer", ModelRef: "gpt-full", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h)

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("provider received %d requests, want 2", len(bodies))
	}
	limitedWire, normalWire := string(bodies[0]), string(bodies[1])
	for _, meta := range []string{`"name":"find_tools"`, `"name":"call_tool"`} {
		if strings.Contains(limitedWire, meta) {
			t.Errorf("limited model still offered %s: %s", meta, limitedWire)
		}
		if !strings.Contains(normalWire, meta) {
			t.Errorf("unmarked model lost %s: %s", meta, normalWire)
		}
	}
	for _, phrase := range []string{"render_ui", "create_artifact", "FIRST", "after the tool result"} {
		if strings.Contains(limitedWire, phrase) {
			t.Errorf("limited model still got visual-first phrase %q: %s", phrase, limitedWire)
		}
		if !strings.Contains(normalWire, phrase) {
			t.Errorf("unmarked model lost visual-first phrase %q: %s", phrase, normalWire)
		}
	}
	// Only the S3-gated features go away; ordinary built-in tools stay.
	if !strings.Contains(limitedWire, `"name":"calculator"`) {
		t.Fatalf("limited model lost its ordinary tools: %s", limitedWire)
	}
}

// Seam 1: even if a stale conversation asks for a meta-tool, the limited
// model never executes it. The user sees a plain failure instead.
func TestSeam1LimitedSupportRefusesMetaToolCalls(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.Header().Set("Content-Type", "text/event-stream")
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, openaiToolSSE("Mencari. ", "meta-1", "call_tool",
				`{"name":"calculator","args":{"expression":"(2+3)*4"}}`))
			return
		}
		writeSSE(w, "Jawaban tanpa tool.")
	}))
	defer srv.Close()

	limited, convID := newLimitedSupportService(t, srv.URL, map[string]bool{"gpt-lite": true})
	h, err := limited.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "cari tool", ModelRef: "gpt-lite", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)
	var failed string
	for _, ev := range events {
		if ev.Type == domain.EventToolExecuted {
			t.Fatalf("limited model executed a tool: %+v", events)
		}
		if ev.Type == domain.EventToolFailed {
			p := payloadOf(t, ev)
			if p["name"] != "call_tool" {
				t.Fatalf("failed tool = %v, want call_tool", p["name"])
			}
			failed, _ = p["error"].(string)
		}
	}
	if !strings.Contains(failed, "limited support") {
		t.Fatalf("meta-tool failure = %q, want a limited-support explanation", failed)
	}
}
