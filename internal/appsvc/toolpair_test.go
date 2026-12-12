package appsvc

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Finding 2 (a): a failing CommitTurnTx must surface as an error, never be
// swallowed while the loop continues from memory.
func TestAppendToolPairSurfacesCommitFailure(t *testing.T) {
	svc, _ := newToolPairService(t)
	run := &domain.Run{ID: "missing-run", ConversationID: "missing-conv"}
	activity := toolPairActivityFixture()
	if err := svc.appendToolPair(context.Background(), run, activity); err == nil {
		t.Fatal("appendToolPair with unknown conversation/run = nil, want the commit error")
	}
}

// Finding 2 (b): replaying the same committed turn (crash between emit and
// checkpoint clear) is a no-op: exactly one canonical pair, usage once.
func TestAppendToolPairReplayIsIdempotent(t *testing.T) {
	svc, store := newToolPairService(t)
	ctx := context.Background()
	run := &domain.Run{ID: "r1", ConversationID: "c1"}
	activity := toolPairActivityFixture()
	if err := svc.appendToolPair(ctx, run, activity); err != nil {
		t.Fatalf("first commit: %v", err)
	}
	if err := svc.appendToolPair(ctx, run, activity); err != nil {
		t.Fatalf("replayed commit: %v, want conflict-ignore no-op", err)
	}
	msgs, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want exactly one canonical pair (2)", len(msgs))
	}
	rows, err := store.ListUsage(ctx, "r1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want usage counted exactly once", len(rows))
	}
}

func toolPairActivityFixture() domain.ToolActivity {
	return domain.ToolActivity{
		AssistantBlocks: []json.RawMessage{json.RawMessage(`{"type":"tool_use","id":"call-1","name":"calculator","input":{"expression":"1+1"}}`)},
		ResultBlocks:    []json.RawMessage{json.RawMessage(`{"type":"tool_result","tool_use_id":"call-1","content":"2"}`)},
		Usage:           &domain.Usage{ProviderID: "p", ModelID: "m", InputTokens: 3, OutputTokens: 10},
	}
}

func newToolPairService(t *testing.T) (*Service, *repositories.Store) {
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
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "T", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateRun(ctx, &domain.Run{ID: "r1", ConversationID: "c1", Status: domain.RunRunning, ModelRef: "m", ModeID: "chat", StartedAt: now}); err != nil {
		t.Fatal(err)
	}
	n := 0
	svc := New(store, Config{Now: time.Now, NewID: func() string { n++; return time.Now().Format("150405") + string(rune('a'+n)) }})
	return svc, store
}
