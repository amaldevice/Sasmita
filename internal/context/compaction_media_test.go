package context_test

import (
	"context"
	"strings"
	"testing"

	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
)

// Compaction replaces a folded media part with one deterministic line. The
// canonical message still carries the media, so the bubble keeps rendering it.
func TestCompactFoldsOmittedMediaIntoOneLine(t *testing.T) {
	image := domain.ContentPart{
		Type: "image", MediaID: "media-1", MIME: "image/png", Name: "whiteboard.png",
		Width: 6, Height: 4,
	}
	history := []domain.Message{
		{ID: "u1", Role: domain.RoleUser, Content: append(domain.TextContent("look at this"), image)},
		message("a1", domain.RoleAssistant, "I see a board"),
		message("u2", domain.RoleUser, "follow up"),
		message("a2", domain.RoleAssistant, "sure"),
	}
	provider := &recordingProvider{text: `{"goal":["Describe the board"]}`}
	compactor := ctxlayout.Compactor{Provider: provider, KeepUserTurns: 1}

	record, active, err := compactor.Compact(context.Background(), "conv-1", "claude-test", "run-1", history)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(record.Summary, "media:") || !strings.Contains(record.Summary, "[image: whiteboard.png]") {
		t.Fatalf("folded media is missing from the summary: %q", record.Summary)
	}
	lines := 0
	for _, line := range strings.Split(record.Summary, "\n") {
		if strings.Contains(line, "whiteboard.png") {
			lines++
		}
	}
	if lines != 1 {
		t.Fatalf("folded media produced %d lines, want one: %q", lines, record.Summary)
	}
	if len(active) == 0 || active[0].Role != domain.RoleSystem ||
		!strings.Contains(active[0].Text(), "[image: whiteboard.png]") {
		t.Fatalf("compacted active context lost the media note: %+v", active)
	}
	if history[0].Content[1].Type != "image" || history[0].Content[1].Name != "whiteboard.png" {
		t.Fatalf("canonical history was rewritten by compaction: %+v", history[0].Content)
	}
}

func TestSummaryRenderOmitsEmptyMediaSection(t *testing.T) {
	rendered := (ctxlayout.Summary{Goal: []string{"ship"}}).Render()
	if strings.Contains(rendered, "media:") {
		t.Fatalf("empty media section changed the summary bytes: %q", rendered)
	}
}
