package integration_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam 1: an explicit deletion removes the conversation and every row and file
// it owns. Shared content-addressed media survives with a new owner, while
// another conversation is untouched (ticket #76, user story 43 in #63).
func TestSeam1DeleteConversationRemovesOwnedRowsAndFiles(t *testing.T) {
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
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Delete", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	for _, conv := range []*domain.Conversation{
		{ID: "conv-own", ProjectID: "p1", Title: "Owned", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now},
		{ID: "conv-keep", ProjectID: "p1", Title: "Keep", ActiveModeID: "chat", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.CreateConversation(ctx, conv); err != nil {
			t.Fatal(err)
		}
	}

	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	imagePath := filepath.Join(dir, "board.png")
	writeSeamPNG(t, imagePath)
	shared, err := mediaStore.Import(ctx, imagePath, "conv-own")
	if err != nil {
		t.Fatal(err)
	}
	// Identical bytes are deduplicated: the row is still owned by conv-own,
	// but conv-keep's canonical history also references the media ID.
	if again, err := mediaStore.Import(ctx, imagePath, "conv-keep"); err != nil || again.ID != shared.ID {
		t.Fatalf("second import = %+v (err %v), want %s", again, err, shared.ID)
	}
	mediaFile := filepath.Join(dir, "media", shared.ID[:2], shared.ID)
	// A second, distinct image is owned only by the conversation being deleted.
	ownedImg := image.NewRGBA(image.Rect(0, 0, 3, 3))
	ownedImg.Set(0, 0, color.RGBA{R: 200, A: 255})
	var ownedBuf bytes.Buffer
	if err := png.Encode(&ownedBuf, ownedImg); err != nil {
		t.Fatal(err)
	}
	ownedImagePath := filepath.Join(dir, "owned.png")
	if err := os.WriteFile(ownedImagePath, ownedBuf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	ownedMedia, err := mediaStore.Import(ctx, ownedImagePath, "conv-own")
	if err != nil {
		t.Fatal(err)
	}
	ownedMediaFile := filepath.Join(dir, "media", ownedMedia.ID[:2], ownedMedia.ID)

	artifactStore := artifacts.NewStore(filepath.Join(dir, "artifacts"))
	artifactStore.DB = db
	artifactService := &artifacts.Service{Store: artifactStore}
	owned, err := artifactService.Create(ctx, artifacts.CreateInput{Source: "<p>owned</p>", SourceKind: artifacts.SourceHTML})
	if err != nil {
		t.Fatal(err)
	}
	sharedArtifact, err := artifactService.Create(ctx, artifacts.CreateInput{Source: "<p>shared</p>", SourceKind: artifacts.SourceHTML})
	if err != nil {
		t.Fatal(err)
	}
	ownedArtifactDir := filepath.Join(dir, "artifacts", owned.ID)
	sharedArtifactDir := filepath.Join(dir, "artifacts", sharedArtifact.ID)

	messages := []*domain.Message{
		{ID: "m-own", ConversationID: "conv-own", Role: domain.RoleUser, CreatedAt: now,
			Content: append(domain.TextContent("delete me"), domain.ContentPart{Type: "image", MediaID: shared.ID, MIME: "image/png"})},
		{ID: "m-keep", ConversationID: "conv-keep", Role: domain.RoleUser, CreatedAt: now,
			Content: append(domain.TextContent("keep me"), domain.ContentPart{Type: "image", MediaID: shared.ID, MIME: "image/png"})},
		{ID: "m-artifact", ConversationID: "conv-own", Role: domain.RoleAssistant, CreatedAt: now,
			Content: domain.TextContent("see " + owned.Ref)},
		{ID: "m-shared-own", ConversationID: "conv-own", Role: domain.RoleAssistant, CreatedAt: now,
			Content: domain.TextContent("see " + sharedArtifact.Ref)},
		{ID: "m-shared-keep", ConversationID: "conv-keep", Role: domain.RoleAssistant, CreatedAt: now,
			Content: domain.TextContent("see " + sharedArtifact.Ref)},
	}
	for _, m := range messages {
		if err := store.AddMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	for _, run := range []*domain.Run{
		{ID: "run-own", ConversationID: "conv-own", Status: domain.RunCompleted, ModelRef: "gpt-test", ModeID: "chat", StartedAt: now},
		{ID: "run-keep", ConversationID: "conv-keep", Status: domain.RunCompleted, ModelRef: "gpt-test", ModeID: "chat", StartedAt: now},
	} {
		if err := store.CreateRun(ctx, run); err != nil {
			t.Fatal(err)
		}
	}
	payload, err := json.Marshal(map[string]any{"version": 1, "artifactId": owned.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendRunEvent(ctx, "run-own", domain.EventRunCompleted, payload); err != nil {
		t.Fatal(err)
	}
	if err := store.AddUsage(ctx, "run-own", domain.Usage{ProviderID: "p", ModelID: "m", InputTokens: 1, Estimated: true}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"appr-own", "appr-keep"} {
		conversationID, runID := "conv-own", "run-own"
		if id == "appr-keep" {
			conversationID, runID = "conv-keep", "run-keep"
		}
		if err := store.CreateApproval(ctx, &domain.Approval{
			ID: id, RunID: runID, ConversationID: conversationID, CallID: "call-1",
			ToolID: "read_project_file", Mode: "chat", ProjectID: "p1", Status: domain.ApprovalPending,
			Arguments: json.RawMessage(`{}`), ArgsHash: "args", PolicyHash: "policy",
			Action: "read", Resource: "note.txt", Impact: "none", CreatedAt: now,
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{"run-own", "approval.run-own", "run-keep", "approval.run-keep"} {
		if err := store.SaveCheckpoint(ctx, key, []byte("state")); err != nil {
			t.Fatal(err)
		}
	}

	svc := appsvc.New(store, appsvc.Config{Artifacts: artifactService, Media: mediaStore})
	if err := svc.DeleteConversation(ctx, "conv-own"); err != nil {
		t.Fatal(err)
	}

	if _, err := store.GetConversation(ctx, "conv-own"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("GetConversation after delete = %v, want ErrNotFound", err)
	}
	for _, tc := range []struct {
		name  string
		query string
		args  []any
	}{
		{"messages", `SELECT COUNT(*) FROM messages WHERE conversation_id = ?`, []any{"conv-own"}},
		{"runs", `SELECT COUNT(*) FROM runs WHERE conversation_id = ?`, []any{"conv-own"}},
		{"run events", `SELECT COUNT(*) FROM run_events WHERE run_id = ?`, []any{"run-own"}},
		{"usage", `SELECT COUNT(*) FROM usage_records WHERE run_id = ?`, []any{"run-own"}},
		{"approvals", `SELECT COUNT(*) FROM approvals WHERE conversation_id = ?`, []any{"conv-own"}},
		{"checkpoints", `SELECT COUNT(*) FROM checkpoints WHERE id IN (?,?)`, []any{"run-own", "approval.run-own"}},
		{"search index", `SELECT COUNT(*) FROM conversation_fts WHERE conversation_id = ?`, []any{"conv-own"}},
		{"owned artifact", `SELECT COUNT(*) FROM artifacts WHERE id = ?`, []any{owned.ID}},
		{"owned artifact versions", `SELECT COUNT(*) FROM artifact_versions WHERE artifact_id = ?`, []any{owned.ID}},
		{"owned media", `SELECT COUNT(*) FROM media_items WHERE id = ?`, []any{ownedMedia.ID}},
	} {
		if got := countDeleteRows(t, db, tc.query, tc.args...); got != 0 {
			t.Errorf("%s remaining after delete = %d, want 0", tc.name, got)
		}
	}
	if _, err := os.Stat(ownedArtifactDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("owned artifact directory remains: %v", err)
	}
	if _, err := os.Stat(ownedMediaFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("owned media file remains: %v", err)
	}

	// Shared bytes and the artifact referenced from another canonical history
	// are kept. The media row moves to the other conversation so it is not
	// cascaded away with the deleted one.
	item, err := store.GetMediaItem(ctx, shared.ID)
	if err != nil || item.ConversationID != "conv-keep" {
		t.Fatalf("shared media item = %+v (err %v), want owner conv-keep", item, err)
	}
	if _, err := os.Stat(mediaFile); err != nil {
		t.Errorf("shared media file is gone: %v", err)
	}
	if got := countDeleteRows(t, db, `SELECT COUNT(*) FROM artifacts WHERE id = ?`, sharedArtifact.ID); got != 1 {
		t.Errorf("shared artifact rows = %d, want 1", got)
	}
	if _, err := os.Stat(sharedArtifactDir); err != nil {
		t.Errorf("shared artifact directory is gone: %v", err)
	}
	if _, err := store.GetConversation(ctx, "conv-keep"); err != nil {
		t.Fatalf("other conversation was removed: %v", err)
	}
	for _, tc := range []struct {
		name  string
		query string
		args  []any
	}{
		{"other messages", `SELECT COUNT(*) FROM messages WHERE conversation_id = ?`, []any{"conv-keep"}},
		{"other approvals", `SELECT COUNT(*) FROM approvals WHERE conversation_id = ?`, []any{"conv-keep"}},
		{"other checkpoints", `SELECT COUNT(*) FROM checkpoints WHERE id IN (?,?)`, []any{"run-keep", "approval.run-keep"}},
	} {
		if got := countDeleteRows(t, db, tc.query, tc.args...); got == 0 {
			t.Errorf("%s were removed with the other conversation", tc.name)
		}
	}
	hits, err := store.SearchConversations(ctx, "delete me", 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, hit := range hits {
		if hit.ConversationID == "conv-own" {
			t.Errorf("deleted conversation still in search results: %+v", hit)
		}
	}
	hits, err = store.SearchConversations(ctx, "keep me", 10)
	if err != nil || len(hits) == 0 || hits[0].ConversationID != "conv-keep" {
		t.Fatalf("search after delete = %+v (err %v), want conv-keep", hits, err)
	}

	// Deletion is a user action, never an automatic cleanup: repeating it is
	// an error rather than a silent no-op.
	if err := svc.DeleteConversation(ctx, "conv-own"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second delete = %v, want ErrNotFound", err)
	}
}

func countDeleteRows(t *testing.T, db *sql.DB, query string, args ...any) int {
	t.Helper()
	var count int
	if err := db.QueryRow(query, args...).Scan(&count); err != nil {
		t.Fatal(fmt.Errorf("count rows with %q: %w", query, err))
	}
	return count
}
