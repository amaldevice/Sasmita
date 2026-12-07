package integration_test

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// titleProvider is a minimal [OI]-compatible fake: it only needs to complete a
// run so the auto-title seam can be observed end to end.
type titleProvider struct{}

func (titleProvider) Name() string { return "title-fake" }

func (titleProvider) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "ok"})
	return nil
}

func newTitleService(t *testing.T) (*appsvc.Service, *repositories.Store) {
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
		Provider: titleProvider{}, DefaultModel: "gpt-test", NewID: newIDGenerator(),
	})
	return svc, store
}

// Ticket #138: the first turn replaces the localized placeholder title with a
// title derived from the user's message, and the FTS trigger makes it
// searchable without a second write.
func TestAutoTitleFromFirstTurn(t *testing.T) {
	ctx := context.Background()
	svc, store := newTitleService(t)

	conv, err := svc.CreateConversation(ctx, "p1", "New chat", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: conv.ID, Text: "Tune SQLite connection pooling", ModelRef: "gpt-test", ModeID: "chat",
	})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h)

	stored, err := store.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Title != "Tune SQLite connection pooling" {
		t.Fatalf("title = %q, want the derived first-turn title", stored.Title)
	}

	// The sidebar `Recent` read model must see the same title.
	recent, _, err := svc.ListRecentConversations(ctx, "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(recent) != 1 || recent[0].Title != stored.Title {
		t.Fatalf("recent conversations = %+v, want title %q", recent, stored.Title)
	}

	// Search keywords from the auto title return the conversation.
	results, err := svc.SearchConversations(ctx, "pooling", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || results[0].ConversationID != conv.ID {
		t.Fatalf("search for title keyword = %+v, want conversation %q", results, conv.ID)
	}
}

// The Indonesian placeholder is created by the same frontend locale table and
// must be recognised too.
func TestAutoTitleReplacesLocalizedPlaceholder(t *testing.T) {
	ctx := context.Background()
	svc, store := newTitleService(t)

	conv, err := svc.CreateConversation(ctx, "p1", "Percakapan baru", "chat")
	if err != nil {
		t.Fatal(err)
	}
	h, err := svc.StartRun(ctx, domain.StartRunRequest{ConversationID: conv.ID, Text: "Ringkas arsitektur basis data"})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h)

	stored, err := store.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Title != "Ringkas arsitektur basis data" {
		t.Fatalf("title = %q, want the derived first-turn title", stored.Title)
	}
}

// A manually renamed conversation is never overwritten by later turns.
func TestAutoTitlePreservesManualTitle(t *testing.T) {
	ctx := context.Background()
	svc, store := newTitleService(t)

	conv, err := svc.CreateConversation(ctx, "p1", "New chat", "chat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RenameConversation(ctx, conv.ID, "Budget review"); err != nil {
		t.Fatal(err)
	}
	h, err := svc.StartRun(ctx, domain.StartRunRequest{ConversationID: conv.ID, Text: "unrelated first question"})
	if err != nil {
		t.Fatal(err)
	}
	drain(t, h)

	stored, err := store.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Title != "Budget review" {
		t.Fatalf("title = %q, want the user's manual title preserved", stored.Title)
	}
}

// The placeholder check must key off the same frontend locale table that
// creates the placeholder, in both locales.
func TestPlaceholderTitlesMatchFrontend(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/lib/i18n.svelte.ts")
	if err != nil {
		t.Fatal(err)
	}
	matches := regexp.MustCompile(`newTitle: '([^']+)'`).FindAllStringSubmatch(string(raw), -1)
	if len(matches) != 2 {
		t.Fatalf("found %d newTitle locale strings, want 2", len(matches))
	}
	for _, m := range matches {
		if !domain.IsPlaceholderConversationTitle(m[1]) {
			t.Errorf("frontend placeholder %q is not recognised by domain.IsPlaceholderConversationTitle", m[1])
		}
	}
}
