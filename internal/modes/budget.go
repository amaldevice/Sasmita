package modes

import "time"

// WebSearchBudget is the per-run search limit for a Mode: maximum calls, the
// window those calls are counted in, and the agent tool-turn ceiling. Keeping
// the three numbers together avoids divergent copies in the tool and runner.
func WebSearchBudget(mode string) (calls int, window time.Duration, maxTurns int) {
	if mode == ModeRiset {
		return 6, 90 * time.Second, 10
	}
	return 2, 30 * time.Second, 4
}
