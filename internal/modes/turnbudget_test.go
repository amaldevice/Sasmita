package modes_test

import (
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/modes"
)

// #231: the turn limit is Mode configuration, decoupled from the web-search
// budget (which stays a calls/window limit).
func TestModeTurnBudgetDefaults231(t *testing.T) {
	want := map[string]int{
		modes.ModeChat:       8,
		modes.ModePenulisan:  8,
		modes.ModeAnalisData: 12,
		modes.ModeCoding:     12,
		modes.ModeRiset:      16,
	}
	got := map[string]int{}
	for _, m := range modes.List() {
		got[m.ID] = m.MaxTurns
	}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("Mode %s MaxTurns = %d, want %d", id, got[id], w)
		}
	}
	if modes.DefaultMaxTurns != 8 {
		t.Errorf("DefaultMaxTurns = %d, want 8 (custom Modes inherit it)", modes.DefaultMaxTurns)
	}
	// Web-search budget is unchanged and carries no turn limit.
	if calls, window := modes.WebSearchBudget(modes.ModeRiset); calls != 6 || window != 90*time.Second {
		t.Errorf("Riset web-search budget = %d/%s, want 6/90s", calls, window)
	}
	if calls, window := modes.WebSearchBudget(modes.ModeChat); calls != 2 || window != 30*time.Second {
		t.Errorf("Chat web-search budget = %d/%s, want 2/30s", calls, window)
	}
}
