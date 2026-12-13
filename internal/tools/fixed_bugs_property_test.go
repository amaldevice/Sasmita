package tools

import (
	"context"
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/model"
)

type pathProbe struct {
	Rel      string
	Inside   bool
	WithRoot bool
}

func (pathProbe) Generate(r *rand.Rand, _ int) reflect.Value {
	inside := r.Intn(2) == 0
	withRoot := r.Intn(2) == 0
	escapes := []string{"../secret.txt", "../../secret.txt", "sub/../../secret.txt", "/etc/passwd"}
	rel := "notes/ok.txt"
	if !inside {
		rel = escapes[r.Intn(len(escapes))]
	}
	return reflect.ValueOf(pathProbe{
		Rel:      rel,
		Inside:   inside,
		WithRoot: withRoot,
	})
}

// Bug fix 615412e: read_project_file must reject empty project/attachment scopes
// and never escape project roots via .. segments or absolute paths.
func TestPropertyFileToolScopeAndTraversalContainment(t *testing.T) {
	base := t.TempDir()
	projRoot := filepath.Join(base, "project")
	outsideSecret := filepath.Join(base, "secret.txt")
	insideFile := filepath.Join(projRoot, "notes", "ok.txt")
	if err := os.MkdirAll(filepath.Dir(insideFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(insideFile, []byte("inside-content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outsideSecret, []byte("outside-secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	reg := New(Config{WorkspaceRoots: []string{projRoot}})

	err := quick.Check(func(p pathProbe) bool {
		ctx := context.Background()
		if !p.WithRoot {
			ctx = WithScope(ctx, Scope{}) // Explicitly override fallback roots with empty per-run scope.
		} else {
			ctx = WithScope(ctx, Scope{Roots: []string{projRoot}})
		}
		target := p.Rel
		if !p.Inside && p.Rel == "/etc/passwd" {
			target = outsideSecret
		}
		args, _ := json.Marshal(map[string]string{"path": target})
		res, execErr := reg.Execute(ctx, model.ToolCall{Name: "read_project_file", Input: args})

		if !p.WithRoot || !p.Inside {
			return execErr != nil
		}
		return execErr == nil && res.Output == "inside-content"
	}, &quick.Config{MaxCount: 100})
	if err != nil {
		t.Fatal(err)
	}
}
