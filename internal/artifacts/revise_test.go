package artifacts_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/artifacts"
)

// Every revise attempt is observable in the artifact's history, even when
// validation rejects it. The rejected attempt never becomes a version, so the
// last valid version stays current and is still the one served (#84).
func TestRejectedSourceRecordsAttemptAndKeepsValidVersion(t *testing.T) {
	store := artifacts.NewStore(t.TempDir())
	store.NewID = func() string { return "revise1" }
	svc := &artifacts.Service{Store: store}
	ctx := context.Background()

	first, err := svc.Create(ctx, artifacts.CreateInput{Source: "<p>good</p>", SourceKind: artifacts.SourceHTML})
	if err != nil {
		t.Fatal(err)
	}
	before, err := first.Latest()
	if err != nil {
		t.Fatal(err)
	}

	_, err = svc.Rewrite(ctx, first.ID, artifacts.RewriteInput{Source: "  ", SourceKind: artifacts.SourceHTML})
	var rejection *artifacts.ValidationError
	if !errors.As(err, &rejection) {
		t.Fatalf("rewrite error = %v, want *artifacts.ValidationError", err)
	}
	if !strings.Contains(rejection.Reason, artifacts.ErrEmptySource.Error()) {
		t.Fatalf("reason = %q", rejection.Reason)
	}

	after, err := store.Load(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Versions) != 1 {
		t.Fatalf("versions after rejection = %d, want 1", len(after.Versions))
	}
	if len(after.Attempts) != 1 {
		t.Fatalf("attempts after rejection = %d, want 1", len(after.Attempts))
	}
	attempt := after.Attempts[0]
	if attempt.Number != before.Number+1 || attempt.Outcome != artifacts.AttemptRejected {
		t.Fatalf("attempt = %+v, want rejected attempt for version %d", attempt, before.Number+1)
	}
	if !strings.Contains(attempt.Reason, artifacts.ErrEmptySource.Error()) {
		t.Fatalf("attempt reason = %q", attempt.Reason)
	}
	latest, err := after.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if latest.Source != before.Source || latest.Number != before.Number {
		t.Fatalf("valid version changed: %+v -> %+v", before, latest)
	}

	// A later valid attempt appends a version and stays current.
	if _, err := svc.Rewrite(ctx, first.ID, artifacts.RewriteInput{Source: "<p>better</p>", SourceKind: artifacts.SourceHTML}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := store.Load(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	current, err := reloaded.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if current.Source != "<p>better</p>" || current.Number != before.Number+1 {
		t.Fatalf("current version = %+v, want version %d with new source", current, before.Number+1)
	}
	if len(reloaded.Attempts) != 2 || reloaded.Attempts[1].Outcome != artifacts.AttemptValid {
		t.Fatalf("attempts = %+v, want a second valid attempt", reloaded.Attempts)
	}
}
