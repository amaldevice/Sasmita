package integration_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func newFrozeService(t *testing.T) (*appsvc.Service, *artifacts.Store) {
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
	artifactStore := artifacts.NewStore(t.TempDir())
	artifactStore.NewID = func() string { return "frozeart" }
	editor := &artifacts.Service{Store: artifactStore}
	svc := appsvc.New(store, appsvc.Config{
		Provider: &approvalProvider{}, DefaultModel: "fake", EnableTools: true, Artifacts: editor,
	})
	return svc, artifactStore
}

func documentHasScript(t *testing.T, handler http.Handler, ref string) bool {
	t.Helper()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, ref+"/", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("document = %d: %s", w.Code, w.Body.String())
	}
	return strings.Contains(w.Body.String(), "script.js") || strings.Contains(w.Body.String(), "createElement")
}

// Watchdog freeze stops the handler from auto-running scripts. A later model
// edit appends a version but keeps the artifact frozen; only the user-driven
// recovery makes the newest version runnable again.
func TestSeam1FrozenArtifactRecoveryServesNewVersion(t *testing.T) {
	ctx := context.Background()
	svc, store := newFrozeService(t)
	created, err := svc.CreateArtifact(ctx, artifacts.CreateInput{
		Source: `export default () => <p>first</p>;`, SourceKind: artifacts.SourceJSX,
	})
	if err != nil {
		t.Fatal(err)
	}
	handler := artifacts.NewHandler(store)
	if !documentHasScript(t, handler, created.Ref) {
		t.Fatal("fresh artifact did not serve its script")
	}

	if err := svc.MarkArtifactFroze(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if documentHasScript(t, handler, created.Ref) {
		t.Fatal("frozen artifact still auto-ran")
	}

	edited, err := svc.EditArtifact(ctx, created.ID, []artifacts.Edit{{Old: "first", New: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Status != artifacts.StatusFrozeView || len(edited.Versions) != 2 {
		t.Fatalf("edited frozen artifact = %+v", edited)
	}
	if documentHasScript(t, handler, created.Ref) {
		t.Fatal("a model edit silently cleared the watchdog freeze")
	}

	if err := svc.RecoverArtifact(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	recovered, err := svc.OpenArtifact(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Status != artifacts.StatusOK {
		t.Fatalf("recovered artifact = %+v", recovered)
	}
	if !documentHasScript(t, handler, created.Ref) {
		t.Fatal("recovered artifact did not serve the new version")
	}
}
