package agent

import "testing"

// Finding 10: intermediate text exists, but the budget-exhausted extra
// request yields no new text → the run must fail.
func TestTurnBudgetExtraRequestWithoutNewTextFails(t *testing.T) {
	p := &budgetProvider231{mode: "intermediate-text-extra-empty"}
	_, _, tool, err := runBudget231(t, p)
	if err == nil {
		t.Fatal("run error = nil, want failure when the extra request yields no new text")
	}
	if tool.execs != 1 {
		t.Fatalf("tool executions = %d, want 1 (final and extra calls suppressed)", tool.execs)
	}
	if p.calls != 3 {
		t.Fatalf("provider calls = %d, want 3 (2 turns + exactly 1 extra)", p.calls)
	}
}
