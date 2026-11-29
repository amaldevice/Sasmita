package integration_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam 1: clipboard bytes go through the same bounded import path as a picked
// file. Only the opaque media ID and a preview URL cross back to the renderer;
// the bytes stay in the app-owned store and canonical history keeps the ID.
func TestSeam1PastedBytesUseThePickerImportPath(t *testing.T) {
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
	repo := repositories.New(db)
	now := time.Now()
	if err := repo.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Paste", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateConversation(ctx, &domain.Conversation{
		ID: "conv-paste", ProjectID: "p1", Title: "Paste", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	store := media.NewStore(filepath.Join(dir, "media"), repo)
	bindings := desktop.NewService(nil)
	bindings.SetMedia(media.NewService(store))

	original := writeSeamPNG(t, filepath.Join(dir, "whiteboard.png"))
	items, err := bindings.AttachMedia(ctx, desktop.PasteMediaRequestDTO{
		ConversationID: "conv-paste",
		Name:           "pasted/../whiteboard.png",
		Data:           base64.StdEncoding.EncodeToString(original),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("pasted attachments = %+v, want one image", items)
	}
	if items[0].Kind != "image" || items[0].MIME != "image/png" {
		t.Fatalf("pasted attachment = %+v, want an imported PNG", items[0])
	}
	if items[0].Name != "whiteboard.png" {
		t.Fatalf("pasted name = %q, want the clipboard file name", items[0].Name)
	}
	if items[0].PreviewURL != "media://"+items[0].ID || items[0].Path != "" {
		t.Fatalf("pasted preview = %+v, want only an opaque media route", items[0])
	}
	if raw, _ := json.Marshal(items); strings.Contains(string(raw), "base64") {
		t.Fatalf("attach DTO carried image bytes: %s", raw)
	}

	stored, err := store.Get(ctx, items[0].ID)
	if err != nil || stored.Name != "whiteboard.png" || stored.ConversationID != "conv-paste" {
		t.Fatalf("stored media = %+v (err %v)", stored, err)
	}

	// The same bytes picked from disk deduplicate to the same media ID.
	picked, err := bindings.ImportAttachments(ctx, "conv-paste", []string{filepath.Join(dir, "whiteboard.png")})
	if err != nil || len(picked) != 1 || picked[0].ID != items[0].ID {
		t.Fatalf("picker result = %+v (err %v), want the pasted media ID", picked, err)
	}

	// The byte payload is bounded before it is decoded or written to disk.
	oversized := desktop.PasteMediaRequestDTO{
		ConversationID: "conv-paste",
		Name:           "big.png",
		Data:           base64.StdEncoding.EncodeToString(make([]byte, media.MaxImageBytes+1)),
	}
	if _, err := bindings.AttachMedia(ctx, oversized); err == nil || !strings.Contains(err.Error(), string(media.CodeTooLarge)) {
		t.Fatalf("oversized paste error = %v, want %s", err, media.CodeTooLarge)
	}
}
