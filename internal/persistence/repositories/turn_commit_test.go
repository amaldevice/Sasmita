package repositories_test

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

func seedCommitConversation(t *testing.T, store *repositories.Store) {
	t.Helper()
	ctx := context.Background()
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
}

func turnPair(idA, idU string) (*domain.Message, *domain.Message) {
	now := time.Now()
	return &domain.Message{
		ID: idA, ConversationID: "c1", Role: domain.RoleAssistant, CreatedAt: now,
		Content: []domain.ContentPart{{Type: "tool_use", Raw: json.RawMessage(`{"type":"tool_use","id":"c1","name":"calculator","input":{}}`)}},
	}, &domain.Message{
		ID: idU, ConversationID: "c1", Role: domain.RoleUser, CreatedAt: now,
		Content: []domain.ContentPart{{Type: "tool_result", Raw: json.RawMessage(`{"type":"tool_result","tool_use_id":"c1","content":"2"}`)}},
	}
}

// A completed turn commits assistant + results + per-turn usage atomically:
// a failure on the second insert leaves nothing behind.
func TestCommitTurnTxIsAtomic228(t *testing.T) {
	store := newStore(t, filepath.Join(t.TempDir(), "sasmita.db"))
	seedCommitConversation(t, store)
	ctx := context.Background()

	a, u := turnPair("a1", "a1") // duplicate ID forces the second insert to fail
	usage := &domain.Usage{ProviderID: "p", ModelID: "m", InputTokens: 3, OutputTokens: 10}
	if err := store.CommitTurnTx(ctx, a, u, usage, "r1"); err == nil {
		t.Fatal("CommitTurnTx with duplicate message ID must fail")
	}
	msgs, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(msgs) != 0 {
		t.Fatalf("partial turn leaked into history: %+v", msgs)
	}
	if rows, _ := store.ListUsage(ctx, "r1"); len(rows) != 0 {
		t.Fatalf("partial turn leaked usage: %+v", rows)
	}

	a, u = turnPair("a1", "u1")
	if err := store.CommitTurnTx(ctx, a, u, usage, "r1"); err != nil {
		t.Fatal(err)
	}
	msgs, _ = store.ListMessages(ctx, "c1", 0)
	if len(msgs) != 2 || msgs[0].Role != domain.RoleAssistant || msgs[1].Role != domain.RoleUser {
		t.Fatalf("committed turn = %+v, want assistant then user", msgs)
	}
	rows, _ := store.ListUsage(ctx, "r1")
	if len(rows) != 1 || rows[0].OutputTokens != 10 {
		t.Fatalf("usage rows = %+v, want the single per-turn row", rows)
	}
}

// Finding 2 (b) at the store seam: replaying the identical committed turn
// (same deterministic message IDs) is a no-op — one pair, usage counted once.
func TestCommitTurnTxReplayIsIdempotent(t *testing.T) {
	store := newStore(t, filepath.Join(t.TempDir(), "sasmita.db"))
	seedCommitConversation(t, store)
	ctx := context.Background()
	usage := &domain.Usage{ProviderID: "p", ModelID: "m", InputTokens: 3, OutputTokens: 10}
	a, u := turnPair("a1", "u1")
	if err := store.CommitTurnTx(ctx, a, u, usage, "r1"); err != nil {
		t.Fatal(err)
	}
	a, u = turnPair("a1", "u1")
	if err := store.CommitTurnTx(ctx, a, u, usage, "r1"); err != nil {
		t.Fatalf("replayed CommitTurnTx: %v, want conflict-ignore no-op", err)
	}
	msgs, _ := store.ListMessages(ctx, "c1", 0)
	if len(msgs) != 2 {
		t.Fatalf("messages = %d, want exactly one canonical pair", len(msgs))
	}
	rows, _ := store.ListUsage(ctx, "r1")
	if len(rows) != 1 {
		t.Fatalf("usage rows = %d, want usage counted exactly once", len(rows))
	}
}

// Finding 9: conversation deletion also removes the ACP blob keyed by its
// root run (matching native checkpoint deletion).
func TestDeleteConversationRemovesACPCheckpoint226(t *testing.T) {
	store := newStore(t, filepath.Join(t.TempDir(), "sasmita.db"))
	seedCommitConversation(t, store)
	ctx := context.Background()
	if err := store.SaveCheckpoint(ctx, "acp.r1", []byte(`{"version":1,"runId":"r1"}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.LoadCheckpoint(ctx, "acp.r1"); !ok {
		t.Fatal("acp checkpoint missing after save")
	}
	if _, err := store.DeleteConversation(ctx, "c1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.LoadCheckpoint(ctx, "acp.r1"); ok {
		t.Fatal("acp checkpoint retained after conversation deletion")
	}
}

func TestDeleteCheckpoint228(t *testing.T) {
	store := newStore(t, filepath.Join(t.TempDir(), "sasmita.db"))
	ctx := context.Background()
	if err := store.SaveCheckpoint(ctx, "approval.r1", []byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.LoadCheckpoint(ctx, "approval.r1"); !ok {
		t.Fatal("checkpoint missing after save")
	}
	if err := store.DeleteCheckpoint(ctx, "approval.r1"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := store.LoadCheckpoint(ctx, "approval.r1"); ok {
		t.Fatal("checkpoint still present after delete")
	}
	// Deleting an absent checkpoint is not an error (terminal cleanup is idempotent).
	if err := store.DeleteCheckpoint(ctx, "approval.r1"); err != nil {
		t.Fatalf("second delete: %v", err)
	}
}
