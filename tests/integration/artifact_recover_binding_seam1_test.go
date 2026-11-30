package integration_test

import (
	"context"
	"testing"

	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/desktop"
)

// The user's explicit Run crosses the same typed binding the renderer uses. A
// frozen artifact keeps its appended version unpublished until that call; the
// watchdog itself never recovers anything.
func TestArtifactRecoverBindingServesNewVersion(t *testing.T) {
	ctx := context.Background()
	svc, store := newFrozeService(t)
	bindings := desktop.NewService(svc)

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
	edited, err := svc.EditArtifact(ctx, created.ID, []artifacts.Edit{{Old: "first", New: "second"}})
	if err != nil {
		t.Fatal(err)
	}
	if edited.Status != artifacts.StatusFrozeView || len(edited.Versions) != 2 {
		t.Fatalf("edited frozen artifact = %+v", edited)
	}
	if documentHasScript(t, handler, created.Ref) {
		t.Fatal("watchdog freeze did not hold across a model edit")
	}

	if err := bindings.RecoverArtifact(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	recovered, err := svc.OpenArtifact(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.Status != artifacts.StatusOK || len(recovered.Versions) != 2 {
		t.Fatalf("recovered artifact = %+v", recovered)
	}
	if !documentHasScript(t, handler, created.Ref) {
		t.Fatal("recovered artifact did not serve the newest version")
	}
}
