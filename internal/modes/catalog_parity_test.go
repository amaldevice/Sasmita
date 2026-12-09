package modes_test

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/modes"
)

// #211: static guidance steers artifacts to self-contained crisp visuals and
// away from unbundled runtime stubs, without dropping the #30 keywords.
func TestVisualFirstGuidesCrispSelfContainedArtifacts(t *testing.T) {
	for _, want := range []string{
		"render_ui", "create_artifact", "FIRST", "after the tool result", "Simple answers stay text",
		"resize()", "devicePixelRatio", "inline SVG", "bundled = false",
	} {
		if !strings.Contains(modes.VisualFirstInstructions, want) {
			t.Fatalf("VisualFirstInstructions missing %q: %s", want, modes.VisualFirstInstructions)
		}
	}
	// Drift alarm (ADR-0001): pinned by hash, not self-compared. Update
	// consciously when guidance text changes — that review is the point.
	const wantHash = "ad71fac2bc60bd8c5401c6debd599acc59022a07a547e1a0fede002913fedbd3"
	sum := sha256.Sum256([]byte(modes.VisualFirstInstructions))
	if got := hex.EncodeToString(sum[:]); got != wantHash {
		t.Fatalf("VisualFirstInstructions drifted: sha256=%s, want %s (update consciously if guidance text changed)", got, wantHash)
	}
}

// The frontend mirror is a deliberate seam-2 fake: Playwright has no Go process.
// This test is the single source of truth check — both sides read the shared
// fixture, so a Mode added on one side only fails here.
func TestCatalogMatchesFrontendFixture(t *testing.T) {
	raw, err := os.ReadFile("../../frontend/src/fixtures/modes.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture []modes.Mode
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	got := modes.List()
	if !reflect.DeepEqual(got, fixture) {
		t.Fatalf("Mode catalog drifted from frontend fixture\nbackend: %+v\nfixture: %+v", got, fixture)
	}
	// query_table ships with Analis Data (ticket #74) and nowhere else.
	enabledIn := []string{}
	for _, mode := range got {
		for _, tool := range mode.ToolsetIDs {
			if tool == "query_table" {
				enabledIn = append(enabledIn, mode.ID)
			}
		}
	}
	if len(enabledIn) != 1 || enabledIn[0] != modes.ModeAnalisData {
		t.Fatalf("query_table enabled in Modes %v, want only %s", enabledIn, modes.ModeAnalisData)
	}
	selected, err := modes.Select(modes.ModeAnalisData)
	if err != nil || !selected.Available {
		t.Fatalf("Analis Data is not selectable: %+v, %v", selected, err)
	}
}
