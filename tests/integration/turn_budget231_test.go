package integration_test

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// budgetCalcProvider231 proposes calculator on turns 1-2 and answers on the
// extra (budget-exhausted) request.
type budgetCalcProvider231 struct{ calls int }

func (*budgetCalcProvider231) Name() string { return "turn-budget-fake" }

func (p *budgetCalcProvider231) Stream(_ context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.calls++
	if p.calls >= 3 {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "Jawaban akhir."})
		return nil
	}
	emit(model.StreamEvent{Kind: model.EventToolUse, ToolCall: &model.ToolCall{
		ID: fmt.Sprintf("calc-%d", p.calls), Name: "calculator", Input: json.RawMessage(`{"expression":"1+1"}`),
	}})
	return nil
}

func budgetUserModeInput231(name string) appsvc.UserModeInput {
	return appsvc.UserModeInput{
		Name: name, ToolIDs: []string{"calculator"},
		Workspace: "none", PermissionProfile: "read-only", ContextPolicy: "full-history",
	}
}

// #231 end to end: a custom Mode overriding MaxTurns to 2 reaches the budget,
// the context note lands in canonical history, the final tool call is not
// executed (one real result + one budget-exhausted result), the extra request
// answers, and run.turn_budget_reached is emitted. Custom Modes without an
// override inherit 8.
func TestTurnBudgetCustomModeEndToEnd231(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	provider := &budgetCalcProvider231{}
	svc, store := newApprovalServiceOnDB(t, path, provider, true)

	inherited, err := svc.CreateUserMode(ctx, budgetUserModeInput231("Inherited"))
	if err != nil {
		t.Fatal(err)
	}
	if inherited.MaxTurns != 8 {
		t.Fatalf("custom Mode without override MaxTurns = %d, want inherited 8", inherited.MaxTurns)
	}
	override := budgetUserModeInput231("TwoTurns")
	override.MaxTurns = 2
	limited, err := svc.CreateUserMode(ctx, override)
	if err != nil {
		t.Fatal(err)
	}
	if limited.MaxTurns != 2 {
		t.Fatalf("custom Mode with override MaxTurns = %d, want 2", limited.MaxTurns)
	}
	// The override round-trips through persistence and ListModes.
	for _, mode := range svc.ListModes(ctx) {
		if mode.ID == limited.ID && mode.MaxTurns != 2 {
			t.Fatalf("listed Mode MaxTurns = %d, want persisted override 2", mode.MaxTurns)
		}
	}

	h, err := svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: "c1", Text: "hitung", ModelRef: "fake", ModeID: limited.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	types := map[string]bool{}
	for ev := range h.Events() {
		types[ev.Type] = true
	}
	if !types[domain.EventRunTurnBudgetReached] {
		t.Fatalf("events = %v, want run.turn_budget_reached", types)
	}
	if types[domain.EventRunFailed] {
		t.Fatal("run failed, want completion via the extra-request answer")
	}
	run, err := store.GetRun(ctx, h.RunID)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != domain.RunCompleted {
		t.Fatalf("run status = %s, want completed", run.Status)
	}
	if provider.calls != 3 {
		t.Fatalf("provider calls = %d, want 3 (2 turns + 1 extra)", provider.calls)
	}
	messages, err := store.ListMessages(ctx, "c1", 0)
	if err != nil {
		t.Fatal(err)
	}
	noteFound, budgetResultFound := false, false
	for _, m := range messages {
		for _, part := range m.Content {
			if part.Type == "context_note" && strings.Contains(strings.ToLower(part.Text), "budget") {
				noteFound = true
			}
			if strings.Contains(string(part.Raw), "tool_result") &&
				strings.Contains(strings.ToLower(string(part.Raw)), "budget") {
				budgetResultFound = true
			}
		}
	}
	if !noteFound {
		t.Fatalf("canonical history has no context_note budget note: %+v", messages)
	}
	if !budgetResultFound {
		t.Fatalf("canonical history has no budget-exhausted tool result: %+v", messages)
	}
}
