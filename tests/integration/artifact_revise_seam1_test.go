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
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model/adapters/anthropic"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

const reviseSourceV1 = "<p>first version</p>"

// newReviseService seeds one valid artifact (version 1) and wires a real appsvc
// with the Tier 2 artifact tools enabled. The fake provider decides what the
// model writes on each turn; nothing here reaches into the agent loop.
func newReviseService(t *testing.T, srvURL, artifactsDir string) (*appsvc.Service, *repositories.Store, string) {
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
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", RootURI: "file:///work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	artifactStore := artifacts.NewStore(artifactsDir)
	artifactStore.NewID = func() string { return "revise1" }
	editor := &artifacts.Service{Store: artifactStore}
	if _, err := editor.Create(ctx, artifacts.CreateInput{Source: reviseSourceV1, SourceKind: artifacts.SourceHTML}); err != nil {
		t.Fatal(err)
	}

	svc := appsvc.New(store, appsvc.Config{
		Provider:     anthropic.Adapter{BaseURL: srvURL, ProviderID: "anthropic"},
		DefaultModel: "gpt-test",
		CoalesceSize: 8,
		NewID:        newIDGenerator(),
		EnableTools:  true,
		ArtifactsDir: artifactsDir,
		Artifacts:    editor,
	})
	conv, err := svc.CreateConversation(ctx, "p1", "Revise", "chat")
	if err != nil {
		t.Fatal(err)
	}
	return svc, store, conv.ID
}

func reviseEventsOfType(events []domain.RunEvent, typ string) []domain.RunEvent {
	var out []domain.RunEvent
	for _, ev := range events {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

// Seam 1: a scripted fake model whose first revision fails validation must see
// the reason on the wire, then succeed on the second attempt. Every accepted
// revision is a new immutable version; the first version stays byte-identical.
func TestSeam1ArtifactReviseSucceedsOnSecondAttempt(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	var bodies [][]byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		switch calls.Add(1) {
		case 1:
			fmt.Fprint(w, toolSSE("Revising. ", "tu-1", "rewrite_artifact",
				`{"id":"revise1","source":"","sourceKind":"html"}`))
		case 2:
			fmt.Fprint(w, toolSSE("Revised. ", "tu-2", "rewrite_artifact",
				`{"id":"revise1","source":"<p>fixed version</p>","sourceKind":"html"}`))
		default:
			fmt.Fprint(w, anthropicStreamWithBlocks(`[{"type":"text","text":"Done."}]`,
				`{"input_tokens":11,"output_tokens":3,"cache_creation_input_tokens":0,"cache_read_input_tokens":2}`, "Done."))
		}
	}))
	defer srv.Close()

	artifactsDir := t.TempDir()
	svc, _, convID := newReviseService(t, srv.URL, artifactsDir)
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "fix the visual", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)

	failed := reviseEventsOfType(events, domain.EventToolFailed)
	if len(failed) != 1 {
		t.Fatalf("tool.failed events = %d, want 1: %+v", len(failed), events)
	}
	reason, _ := payloadOf(t, failed[0])["error"].(string)
	if !strings.Contains(reason, artifacts.ErrEmptySource.Error()) {
		t.Fatalf("failure reason %q does not name the validation problem", reason)
	}
	if !strings.Contains(reason, "1 of 3") {
		t.Fatalf("failure reason %q has no bounded-attempt hint", reason)
	}

	executed := reviseEventsOfType(events, domain.EventToolExecuted)
	if len(executed) != 1 || !strings.Contains(fmt.Sprint(payloadOf(t, executed[0])["output"]), "version 2") {
		t.Fatalf("accepted revision did not produce version 2: %+v", executed)
	}
	if len(reviseEventsOfType(events, domain.EventArtifactRejected)) != 0 {
		t.Fatal("artifact.rejected emitted although the model recovered")
	}
	if got := coalescedText(events); !strings.Contains(got, "Done.") {
		t.Fatalf("answer = %q", got)
	}

	// The reason is a tool_result the model sees on its next turn.
	if len(bodies) < 2 || !strings.Contains(string(bodies[1]), artifacts.ErrEmptySource.Error()) {
		t.Fatalf("turn 2 did not replay the rejection reason: %s", bodies[1])
	}

	a, err := artifacts.NewStore(artifactsDir).Load("revise1")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Versions) != 2 {
		t.Fatalf("versions = %d, want 2", len(a.Versions))
	}
	if a.Versions[0].Source != reviseSourceV1 {
		t.Fatalf("version 1 was overwritten: %q", a.Versions[0].Source)
	}
	if a.Versions[1].Source != "<p>fixed version</p>" {
		t.Fatalf("version 2 source = %q", a.Versions[1].Source)
	}
}

// Seam 1: after three rejected attempts the loop stops revising, keeps the
// earlier valid version current, and surfaces the reason as its own event.
func TestSeam1ArtifactReviseStopsAfterThreeAttempts(t *testing.T) {
	ctx := context.Background()
	var calls atomic.Int32
	var bodies [][]byte
	invalid := `{"id":"revise1","source":"","sourceKind":"html"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, body)
		w.Header().Set("Content-Type", "text/event-stream")
		n := calls.Add(1)
		if n <= 3 {
			fmt.Fprint(w, toolSSE("Trying. ", fmt.Sprintf("tu-%d", n), "rewrite_artifact", invalid))
			return
		}
		fmt.Fprint(w, anthropicStreamWithBlocks(`[{"type":"text","text":"I could not fix the visual."}]`,
			`{"input_tokens":20,"output_tokens":6,"cache_creation_input_tokens":0,"cache_read_input_tokens":4}`, "I could not fix the visual."))
	}))
	defer srv.Close()

	artifactsDir := t.TempDir()
	svc, store, convID := newReviseService(t, srv.URL, artifactsDir)
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: convID, Text: "fix the visual", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	events := drain(t, h)

	failed := reviseEventsOfType(events, domain.EventToolFailed)
	if len(failed) != 3 {
		t.Fatalf("tool.failed events = %d, want 3: %+v", len(failed), events)
	}
	for i, ev := range failed {
		p := payloadOf(t, ev)
		reason, _ := p["error"].(string)
		if !strings.Contains(reason, artifacts.ErrEmptySource.Error()) {
			t.Fatalf("attempt %d reason %q", i+1, reason)
		}
		if !strings.Contains(reason, fmt.Sprintf("%d of 3", i+1)) {
			t.Fatalf("attempt %d reason %q has wrong attempt count", i+1, reason)
		}
	}

	rejected := reviseEventsOfType(events, domain.EventArtifactRejected)
	if len(rejected) != 1 {
		t.Fatalf("artifact.rejected events = %d, want 1: %+v", len(rejected), events)
	}
	var p struct {
		ArtifactRef string `json:"artifactRef"`
		Reason      string `json:"reason"`
		Attempts    int    `json:"attempts"`
	}
	if err := json.Unmarshal(rejected[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p.ArtifactRef != "artifact://revise1" || p.Attempts != 3 ||
		!strings.Contains(p.Reason, artifacts.ErrEmptySource.Error()) {
		t.Fatalf("rejection payload = %+v", p)
	}

	// Canonical history stays append-only and every rejection is visible to the
	// model on its following turn.
	for i := 1; i < len(bodies) && i <= 3; i++ {
		if !strings.Contains(string(bodies[i]), artifacts.ErrEmptySource.Error()) {
			t.Fatalf("turn %d did not replay the reason", i+1)
		}
	}
	if calls.Load() != 4 {
		t.Fatalf("provider calls = %d, want 4", calls.Load())
	}
	msgs, err := store.ListMessages(ctx, convID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 8 {
		t.Fatalf("canonical messages = %d, want 8 (3 tool pairs + answer)", len(msgs))
	}

	a, err := artifacts.NewStore(artifactsDir).Load("revise1")
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Versions) != 1 || a.Versions[0].Source != reviseSourceV1 {
		t.Fatalf("rejected revisions overwrote the valid version: %+v", a.Versions)
	}
}
