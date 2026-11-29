package artifacts_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/artifacts"
)

// A rejected source reports a plain-language reason without writing a version.
// The model can use the reason to revise; the last valid version stays current.
func TestRejectedSourceReportsReasonAndKeepsValidVersion(t *testing.T) {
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
	latest, err := after.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if latest.Source != before.Source || latest.Number != before.Number {
		t.Fatalf("valid version changed: %+v -> %+v", before, latest)
	}
}
