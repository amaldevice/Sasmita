package desktop

import (
	"os"
	"strings"
	"testing"
)

func TestACPTerminalScriptCarriesCommandAndStaysOpen(t *testing.T) {
	suffix, content := acpTerminalScript("codex login")
	if !strings.Contains(content, "codex login") {
		t.Fatalf("script missing command:\n%s", content)
	}
	if !strings.Contains(content, "return to Sasmita") {
		t.Fatalf("script missing closing guidance:\n%s", content)
	}
	switch suffix {
	case ".command", ".bat", ".sh":
	default:
		t.Fatalf("unexpected script suffix %q", suffix)
	}

	path, err := writeTerminalScript(suffix, content)
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "codex login") {
		t.Fatalf("written script = %q", data)
	}
}
