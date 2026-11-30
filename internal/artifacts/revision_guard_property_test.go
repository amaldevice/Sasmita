package artifacts_test

import (
	"context"
	"errors"
	"math/rand"
	"testing"

	"github.com/amaldevice/sasmita/internal/artifacts"
)

func guardArtifactService(t *testing.T) (*artifacts.Service, *artifacts.Store) {
	t.Helper()
	store := artifacts.NewStore(t.TempDir())
	store.NewID = func() string { return "guardart" }
	return &artifacts.Service{Store: store}, store
}

func TestArtifactStatusGuardAcceptsOnlyExplicitEdges(t *testing.T) {
	tests := []struct {
		from, to artifacts.Status
		want     bool
	}{
		{artifacts.StatusOK, artifacts.StatusFrozeView, true},
		{artifacts.StatusOK, artifacts.StatusOK, false},
		{artifacts.StatusFrozeView, artifacts.StatusOK, true},
		{artifacts.StatusFrozeView, artifacts.StatusFrozeView, false},
		{artifacts.Status(""), artifacts.StatusOK, false},
	}
	for _, tt := range tests {
		if got := tt.from.CanTransitionTo(tt.to); got != tt.want {
			t.Errorf("%s -> %s = %v, want %v", tt.from, tt.to, got, tt.want)
		}
	}
	if !errors.Is(artifacts.ErrIllegalArtifactTransition, artifacts.ErrIllegalTransition) {
		t.Fatal("ErrIllegalArtifactTransition does not wrap ErrIllegalTransition")
	}
}

// A frozen artifact that is edited or rewritten stays frozen: the watchdog's
// decision is not silently undone by a model turn. Only the explicit recovery
// (a user Run) moves it back to ok. Every call still appends one attempt and
// exactly one version when it succeeds.
func TestRevisionAndFreezeGuardProperty(t *testing.T) {
	ctx := context.Background()
	svc, store := guardArtifactService(t)
	created, err := svc.Create(ctx, artifacts.CreateInput{Source: "<p>start</p>", SourceKind: artifacts.SourceHTML})
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != artifacts.StatusOK || len(created.Attempts) != 0 {
		t.Fatalf("created artifact = %+v", created)
	}

	if err := svc.MarkFroze(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkFroze(ctx, created.ID); !errors.Is(err, artifacts.ErrIllegalArtifactTransition) {
		t.Fatalf("second freeze = %v, want ErrIllegalArtifactTransition", err)
	}
	if err := store.SetStatus(created.ID, artifacts.Status("bogus")); err == nil {
		t.Fatal("unknown status was persisted")
	}

	rng := rand.New(rand.NewSource(126))
	version := 1
	attempts := 0
	for i := 0; i < 24; i++ {
		switch rng.Intn(4) {
		case 0:
			_, err = svc.Edit(ctx, created.ID, []artifacts.Edit{{Old: "start", New: "edited"}})
		case 1:
			_, err = svc.Rewrite(ctx, created.ID, artifacts.RewriteInput{Source: "<p>rewritten</p>", SourceKind: artifacts.SourceHTML})
		case 2:
			_, err = svc.Rewrite(ctx, created.ID, artifacts.RewriteInput{Source: "  ", SourceKind: artifacts.SourceHTML})
		default:
			_, err = svc.Edit(ctx, created.ID, []artifacts.Edit{{Old: "missing", New: "x"}})
		}
		attempts++
		if err == nil {
			version++
		}
		a, loadErr := store.Load(created.ID)
		if loadErr != nil {
			t.Fatal(loadErr)
		}
		if a.Status != artifacts.StatusFrozeView {
			t.Fatalf("iteration %d: a model revision cleared the freeze: %q", i, a.Status)
		}
		if len(a.Attempts) != attempts {
			t.Fatalf("iteration %d: attempts = %d, want %d", i, len(a.Attempts), attempts)
		}
		if len(a.Versions) != version {
			t.Fatalf("iteration %d: versions = %d, want %d", i, len(a.Versions), version)
		}
		for j, v := range a.Versions {
			if v.Number != j+1 {
				t.Fatalf("iteration %d: version numbers %+v are not monotone", i, a.Versions)
			}
		}
	}

	if !artifacts.CanRevise(2) || artifacts.CanRevise(artifacts.MaxReviseAttempts) {
		t.Fatalf("revision budget boundary is wrong: cap = %d", artifacts.MaxReviseAttempts)
	}
	if err := svc.Recover(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	recovered, err := store.Load(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Status != artifacts.StatusOK {
		t.Fatalf("recovered status = %q", recovered.Status)
	}
	if err := svc.Recover(ctx, created.ID); !errors.Is(err, artifacts.ErrIllegalArtifactTransition) {
		t.Fatalf("recover of an ok artifact = %v, want ErrIllegalArtifactTransition", err)
	}
}

// Rewrite changes source kind and manifest; the metadata must reach disk with
// the new immutable version instead of being silently dropped.
func TestRewritePersistsMetadataWithVersion(t *testing.T) {
	ctx := context.Background()
	svc, store := guardArtifactService(t)
	created, err := svc.Create(ctx, artifacts.CreateInput{Source: "<p>start</p>", SourceKind: artifacts.SourceHTML})
	if err != nil {
		t.Fatal(err)
	}
	manifest := artifacts.Manifest{DataRefs: map[string]artifacts.DataRefSpec{
		"data": {Ref: "ref-1", SizeBytes: 8},
	}}
	rewritten, err := svc.Rewrite(ctx, created.ID, artifacts.RewriteInput{
		Source: `export default () => <p>x</p>;`, SourceKind: artifacts.SourceJSX, Manifest: manifest,
	})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := store.Load(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.SourceKind != artifacts.SourceJSX || stored.Manifest.DataRefs["data"].Ref != "ref-1" {
		t.Fatalf("rewrite metadata was not persisted: %+v", stored)
	}
	latest, err := stored.Latest()
	if err != nil {
		t.Fatal(err)
	}
	if latest.Kind != artifacts.SourceJSX || latest.Number != 2 {
		t.Fatalf("latest version = %+v", latest)
	}
	if len(rewritten.Versions) != 2 || len(stored.Versions) != 2 {
		t.Fatalf("version counts = %d / %d", len(rewritten.Versions), len(stored.Versions))
	}
}
