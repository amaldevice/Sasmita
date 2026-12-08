package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestListResources(t *testing.T) {
	dir := t.TempDir()
	files := []string{
		"references/guide.md",
		"references/nested/deep.md",
		"references/nested/too/deep.md",
		"scripts/run.sh",
		"assets/logo.png",
		".hidden/secret.md",
		"references/.dot/hide.md",
	}
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got := ListResources(dir)
	joined := strings.Join(got, "\n")
	for _, want := range []string{"references/guide.md", "references/nested/deep.md", "scripts/run.sh", "assets/logo.png"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %v", want, got)
		}
	}
	for _, nope := range []string{"too/deep.md", ".hidden", ".dot"} {
		if strings.Contains(joined, nope) {
			t.Fatalf("should exclude %q from %v", nope, got)
		}
	}
}

func TestListResourcesMissing(t *testing.T) {
	if got := ListResources(t.TempDir()); len(got) != 0 {
		t.Fatalf("got = %v", got)
	}
}
