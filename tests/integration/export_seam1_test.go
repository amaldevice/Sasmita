package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

const exportArtifactSource = "<p>board notes</p>"

// Seam 1: exporting a conversation writes Markdown with relative links and
// copies the media bytes and artifact versions it references. The export is a
// plain read of canonical history, so nothing about the running app changes.
func TestSeam1ConversationExportMarkdownLinksAndFiles(t *testing.T) {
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
	now := time.Now().UTC()
	conv := &domain.Conversation{
		ID: "conv-export", Title: "Whiteboard notes", ActiveModeID: "chat",
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateConversation(ctx, conv); err != nil {
		t.Fatal(err)
	}

	mediaStore := media.NewStore(filepath.Join(dir, "media"), store)
	original := writeSeamPNG(t, filepath.Join(dir, "whiteboard.png"))
	item, err := mediaStore.Import(ctx, filepath.Join(dir, "whiteboard.png"), conv.ID)
	if err != nil {
		t.Fatal(err)
	}

	artifactStore := artifacts.NewStore(filepath.Join(dir, "artifacts"))
	artifactStore.NewID = func() string { return "exportart1" }
	editor := &artifacts.Service{Store: artifactStore}
	if _, err := editor.Create(ctx, artifacts.CreateInput{
		Source: exportArtifactSource, SourceKind: artifacts.SourceHTML,
	}); err != nil {
		t.Fatal(err)
	}

	svc := appsvc.New(store, appsvc.Config{
		Media: mediaStore, Artifacts: editor, DefaultModel: "gpt-test",
		CoalesceSize: 8, NewID: newIDGenerator(),
	})

	if err := store.AddMessage(ctx, &domain.Message{
		ID: "m1", ConversationID: conv.ID, Role: domain.RoleUser,
		Content:   []domain.ContentPart{{Type: "text", Text: "What does the board say?"}, item.ContentPart()},
		CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddMessage(ctx, &domain.Message{
		ID: "m2", ConversationID: conv.ID, Role: domain.RoleAssistant,
		Content: domain.TextContent("It says hello."), CreatedAt: now.Add(time.Minute),
	}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateRun(ctx, &domain.Run{
		ID: "run1", ConversationID: conv.ID, Status: domain.RunCompleted,
		ModelRef: "gpt-test", ModeID: "chat", StartedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AppendRunEvent(ctx, "run1", domain.EventToolArtifact,
		json.RawMessage(`{"version":1,"name":"create_artifact","artifactRef":"artifact://exportart1"}`)); err != nil {
		t.Fatal(err)
	}

	dest := filepath.Join(dir, "export")
	result, err := svc.ExportConversation(ctx, conv.ID, dest)
	if err != nil {
		t.Fatalf("ExportConversation: %v", err)
	}
	if result.Path != dest || result.MarkdownPath != filepath.Join(dest, "conversation.md") {
		t.Fatalf("export paths = %+v", result)
	}
	if result.MediaCount != 1 || result.ArtifactCount != 1 {
		t.Fatalf("export counts = %+v", result)
	}

	markdown, err := os.ReadFile(result.MarkdownPath)
	if err != nil {
		t.Fatal(err)
	}
	text := string(markdown)
	for _, want := range []string{
		"# Whiteboard notes", "What does the board say?", "It says hello.",
		"](" + "media/" + item.ID + ".png)", "](" + "artifacts/exportart1/v1.source)",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("Markdown missing %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "]("+dir) {
		t.Errorf("Markdown must use relative links, got:\n%s", text)
	}

	copiedMedia, err := os.ReadFile(filepath.Join(dest, "media", item.ID+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(copiedMedia, original) {
		t.Fatal("copied media bytes differ from the imported image")
	}
	copiedArtifact, err := os.ReadFile(filepath.Join(dest, "artifacts", "exportart1", "v1.source"))
	if err != nil {
		t.Fatal(err)
	}
	if string(copiedArtifact) != exportArtifactSource {
		t.Fatalf("copied artifact source = %q", copiedArtifact)
	}
	if _, err := os.Stat(filepath.Join(dest, "artifacts", "exportart1", "meta.json")); err != nil {
		t.Fatalf("artifact metadata was not copied: %v", err)
	}
}
