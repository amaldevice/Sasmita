package repositories_test

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Duration is stored on media_items by migration 020, shared with the audio
// lane (ticket #71). The repository owns the SQL; no caller builds statements.
func TestMediaDurationRoundTrip(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now().UTC()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Media", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{
		ID: "conv-1", ProjectID: "p1", Title: "Media", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	item := &domain.MediaItem{
		ID: "abcdef", Hash: "abcdef", Kind: "video", MIME: "video/mp4",
		Size: 10, Name: "clip.mp4", ConversationID: "conv-1", CreatedAt: time.Now().UTC(),
	}
	if err := store.CreateMediaItem(ctx, item); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMediaDuration(ctx, item.ID, 12.345); err != nil {
		t.Fatal(err)
	}
	seconds, err := store.GetMediaDuration(ctx, item.ID)
	if err != nil || math.Abs(seconds-12.345) > 0.001 {
		t.Fatalf("duration = %v (err %v), want 12.345", seconds, err)
	}
}
