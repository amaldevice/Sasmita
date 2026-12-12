package modes

import "time"

// WebSearchBudget is the per-run search limit for a Mode: maximum calls and
// the window those calls are counted in. It is NOT the Turn limit; that is
// Mode.MaxTurns (#231).
func WebSearchBudget(mode string) (calls int, window time.Duration) {
	if mode == ModeRiset {
		return 6, 90 * time.Second
	}
	return 2, 30 * time.Second
}
