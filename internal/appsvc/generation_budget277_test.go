package appsvc_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// seedBudgetTask creates a standalone paused (or failed) report with one done
// section so ExtendBudget and ExportReport/ContinueSection can act on it.
func seedBudgetTask(t *testing.T, store interface {
	CreateGenerationTaskTx(context.Context, *domain.GenerationTask, time.Time) error
}, id string, status domain.GenerationStatus, budget int64) {
	t.Helper()
	now := time.Now()
	task := &domain.GenerationTask{
		ID: id, Title: "Laporan", Status: status,
		OutlineApproved: true, BudgetTokens: budget,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections: []domain.ReportSection{{
			ID: id + "-s1", TaskID: id, OutlineID: "o1", Position: 1, Title: "A",
			State: domain.SectionDone, Content: "paragraf pertama.", CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(context.Background(), task, now); err != nil {
		t.Fatal(err)
	}
}

// Seam (#277, bug 10): 20 concurrent ExtendBudget calls on a paused task.
// Every call that succeeds must be reflected in the stored total: the sum of
// the successful deltas equals the stored budget. On the old read-modify-write
// code, 20 successful calls only added 100-300 of the 2,000.
func TestExtendBudgetConcurrentAddsAllSucceedingDeltas277(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedBudgetTask(t, store, "t-budget", domain.GenerationPaused, 10_000)
	ctx := context.Background()

	const calls = 20
	const delta = int64(100)
	start := make(chan struct{})
	type result struct {
		task *domain.GenerationTask
		err  error
	}
	results := make(chan result, calls)
	var wg sync.WaitGroup
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			task, err := svc.ExtendBudget(ctx, "t-budget", delta)
			results <- result{task, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var succeeded int64
	for r := range results {
		if r.err != nil {
			t.Fatalf("ExtendBudget failed: %v", r.err)
		}
		succeeded++
	}
	final, err := svc.GetGenerationTask(ctx, "t-budget")
	if err != nil {
		t.Fatal(err)
	}
	want := int64(10_000) + succeeded*delta
	if final.BudgetTokens != want {
		t.Fatalf("stored budget = %d, want %d (%d successful additions of %d)",
			final.BudgetTokens, want, succeeded, delta)
	}
}

// Seam (#277): concurrent additions near the maximum are capped at
// maxGenerationBudget (128,000), never exceeding it, and each returned value
// equals the stored value right after that addition.
func TestExtendBudgetConcurrentCapsAtMaximum277(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	const maxBudget = 128_000
	seedBudgetTask(t, store, "t-cap", domain.GenerationPaused, maxBudget-500)
	ctx := context.Background()

	const calls = 20
	const delta = int64(100)
	start := make(chan struct{})
	type result struct {
		task *domain.GenerationTask
		err  error
	}
	results := make(chan result, calls)
	var wg sync.WaitGroup
	for i := 0; i < calls; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			task, err := svc.ExtendBudget(ctx, "t-cap", delta)
			results <- result{task, err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var returned []int64
	for r := range results {
		if r.err != nil {
			t.Fatalf("ExtendBudget failed: %v", r.err)
		}
		if r.task.BudgetTokens > maxBudget {
			t.Fatalf("returned budget = %d, exceeds max %d", r.task.BudgetTokens, maxBudget)
		}
		returned = append(returned, r.task.BudgetTokens)
	}
	final, err := svc.GetGenerationTask(ctx, "t-cap")
	if err != nil {
		t.Fatal(err)
	}
	if final.BudgetTokens != maxBudget {
		t.Fatalf("stored budget = %d, want capped %d", final.BudgetTokens, maxBudget)
	}
	// The returned value of every call must be one of the stored values the
	// additions produced, never a stale snapshot below the final value.
	for _, v := range returned {
		if v < maxBudget-500 || v > maxBudget {
			t.Fatalf("returned budget %d outside [%d,%d]", v, maxBudget-500, maxBudget)
		}
	}
}

// Seam (#277): the value returned by ExtendBudget equals the value stored
// after that addition (not a pre-read snapshot). Sequential calls make the
// expected sequence deterministic.
func TestExtendBudgetReturnsStoredValue277(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedBudgetTask(t, store, "t-seq", domain.GenerationPaused, 1_000)
	ctx := context.Background()
	for i := 1; i <= 3; i++ {
		grown, err := svc.ExtendBudget(ctx, "t-seq", 250)
		if err != nil {
			t.Fatalf("ExtendBudget #%d: %v", i, err)
		}
		stored, err := svc.GetGenerationTask(ctx, "t-seq")
		if err != nil {
			t.Fatal(err)
		}
		if grown.BudgetTokens != stored.BudgetTokens {
			t.Fatalf("ExtendBudget #%d returned %d, stored %d", i, grown.BudgetTokens, stored.BudgetTokens)
		}
	}
}

// Seam (#277): only paused or failed tasks may grow, and non-positive deltas
// are rejected without changing the stored budget.
func TestExtendBudgetRejectsInvalidStatusAndDelta277(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	ctx := context.Background()
	statuses := []domain.GenerationStatus{
		domain.GenerationAwaitingOutline, domain.GenerationDrafting,
		domain.GenerationCompleted, domain.GenerationCancelled,
	}
	for _, status := range statuses {
		id := "t-" + string(status)
		seedBudgetTask(t, store, id, status, 5_000)
		if _, err := svc.ExtendBudget(ctx, id, 100); !errors.Is(err, domain.ErrIllegalTransition) {
			t.Fatalf("ExtendBudget on %s err = %v, want ErrIllegalTransition", status, err)
		}
		stored, err := svc.GetGenerationTask(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if stored.BudgetTokens != 5_000 {
			t.Fatalf("budget on %s changed to %d, want unchanged 5000", status, stored.BudgetTokens)
		}
	}
	seedBudgetTask(t, store, "t-zero", domain.GenerationPaused, 5_000)
	for _, delta := range []int64{0, -100} {
		if _, err := svc.ExtendBudget(ctx, "t-zero", delta); !errors.Is(err, domain.ErrInvalidArgument) {
			t.Fatalf("ExtendBudget(%d) err = %v, want ErrInvalidArgument", delta, err)
		}
	}
	stored, err := svc.GetGenerationTask(ctx, "t-zero")
	if err != nil {
		t.Fatal(err)
	}
	if stored.BudgetTokens != 5_000 {
		t.Fatalf("budget after invalid delta = %d, want unchanged 5000", stored.BudgetTokens)
	}
}

// Seam (#277): an ExtendBudget concurrent with an export does not erase the
// export marker (another column), and the export does not erase the budget
// addition. Export installs the marker via a separate column write; the
// budget write must not rewrite artifact_ids_json from a stale snapshot.
func TestExtendBudgetConcurrentWithExportKeepsBoth277(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedBudgetTask(t, store, "t-export", domain.GenerationPaused, 10_000)
	ctx := context.Background()

	// Run the export and the budget addition concurrently, repeated so the
	// interleaving where both read the same snapshot is exercised. A start
	// barrier releases both goroutines together each iteration.
	for i := 0; i < 10; i++ {
		var wg sync.WaitGroup
		var expErr, budgetErr error
		start := make(chan struct{})
		wg.Add(2)
		go func() {
			defer wg.Done()
			<-start
			_, expErr = svc.ExportReport(ctx, "t-export")
		}()
		go func() {
			defer wg.Done()
			<-start
			_, budgetErr = svc.ExtendBudget(ctx, "t-export", 100)
		}()
		close(start)
		wg.Wait()
		if expErr != nil {
			t.Fatalf("ExportReport: %v", expErr)
		}
		if budgetErr != nil {
			t.Fatalf("ExtendBudget: %v", budgetErr)
		}
	}
	final, err := svc.GetGenerationTask(ctx, "t-export")
	if err != nil {
		t.Fatal(err)
	}
	if final.BudgetTokens != 11_000 {
		t.Fatalf("budget = %d, want 11000 after 10 additions", final.BudgetTokens)
	}
	markers := 0
	for _, id := range final.ArtifactIDs {
		if len(id) > len("export:") && id[:len("export:")] == "export:" {
			markers++
		}
	}
	if markers != 1 {
		t.Fatalf("export markers = %d, want exactly 1: %v", markers, final.ArtifactIDs)
	}
}

// Seam (#277): an ExtendBudget concurrent with a section edit does not erase
// the edit's token usage or content, and the edit does not erase the budget
// addition. The edit is held at the provider after loading its task snapshot
// (which still has the old budget), then the budget addition lands, then the
// edit persists. The edit's persist must not rewrite budget_tokens from its
// stale snapshot, and the budget addition must not erase the edit's usage.
func TestExtendBudgetConcurrentWithEditKeepsBoth277(t *testing.T) {
	p := &editGateProvider{
		started: make(chan struct{}),
		release: make(chan struct{}),
		text:    "paragraf kedua.",
		usage:   &model.Usage{InputTokens: 20, OutputTokens: 10},
	}
	store, svc, _ := newReportUXTestService(t, p)
	seedBudgetTask(t, store, "t-edit-budget", domain.GenerationPaused, 10_000)
	ctx := context.Background()

	type editResult struct {
		section *domain.ReportSection
		err     error
	}
	editDone := make(chan editResult, 1)
	go func() {
		section, err := svc.ContinueSection(ctx, "t-edit-budget", "t-edit-budget-s1", "tambah", 0)
		editDone <- editResult{section, err}
	}()
	select {
	case <-p.started:
	case <-time.After(10 * time.Second):
		t.Fatal("edit never reached the provider")
	}
	// The edit has loaded its snapshot (budget 10,000) and is waiting for the
	// model. A budget addition lands while it waits.
	grown, err := svc.ExtendBudget(ctx, "t-edit-budget", 500)
	if err != nil {
		t.Fatalf("ExtendBudget: %v", err)
	}
	if grown.BudgetTokens != 10_500 {
		t.Fatalf("ExtendBudget returned %d, want 10500", grown.BudgetTokens)
	}
	close(p.release)
	res := <-editDone
	if res.err != nil {
		t.Fatalf("ContinueSection: %v", res.err)
	}
	final, err := svc.GetGenerationTask(ctx, "t-edit-budget")
	if err != nil {
		t.Fatal(err)
	}
	if final.BudgetTokens != 10_500 {
		t.Fatalf("budget = %d, want 10500 (edit persist must not overwrite it)", final.BudgetTokens)
	}
	if final.UsedTokens != 30 {
		t.Fatalf("used tokens = %d, want 30 (edit usage preserved)", final.UsedTokens)
	}
	if len(final.Sections) != 1 || final.Sections[0].Content != "paragraf pertama.\n\nparagraf kedua." {
		t.Fatalf("section content = %+v, want continued body", final.Sections)
	}
}

// editGateProvider blocks its first Stream call until released so a test can
// land a concurrent write while an edit holds its loaded task snapshot.
type editGateProvider struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
	text    string
	usage   *model.Usage
}

func (p *editGateProvider) Name() string { return "edit-gate-report" }

func (p *editGateProvider) Stream(ctx context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.once.Do(func() { close(p.started) })
	<-p.release
	if err := ctx.Err(); err != nil {
		return err
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: p.text})
	if p.usage != nil {
		emit(model.StreamEvent{Kind: model.EventUsage, Usage: p.usage})
	}
	return nil
}

var _ = appsvc.New
