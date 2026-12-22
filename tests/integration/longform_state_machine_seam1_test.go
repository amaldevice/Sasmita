package integration_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func waitForBlockedSection(t *testing.T, provider *reportProvider, position int) {
	t.Helper()
	select {
	case pos := <-provider.started:
		if pos != position {
			t.Fatalf("blocked section = %d, want %d", pos, position)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("report never reached blocked section %d", position)
	}
}

func releaseBlockedProvider(t *testing.T, provider *reportProvider) {
	t.Helper()
	close(provider.proceed)
	select {
	case <-provider.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("interrupted provider stream did not exit")
	}
}

// Seam 1: cancelling mid-section ends the task and durably returns the
// in-flight section to queued. A cancelled task cannot be resumed or cancelled
// again, and a stale in-memory copy cannot revive it.
func TestSeam1LongFormCancelResetsDraftingSection(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	bodies := map[int]string{1: "one", 2: "two", 3: "three"}
	provider := newReportProvider(bodies, 2)
	svc, _ := stateTestService(t, path, provider)
	start, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Quarterly report", Outline: reportOutline(),
		BudgetTokens: 20_000, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ApproveOutline(ctx, start.Task.ID); err != nil {
		t.Fatal(err)
	}
	waitForBlockedSection(t, provider, 2)

	if err := svc.CancelGeneration(ctx, start.Task.ID); err != nil {
		t.Fatalf("CancelGeneration: %v", err)
	}
	// Reload through a fresh store handle: the reset must be on disk, not just
	// in the task pointer the caller still holds.
	db2, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	fresh, err := repositories.New(db2).GetGenerationTask(ctx, start.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Status != domain.GenerationCancelled || fresh.Sections[1].State != domain.SectionQueued ||
		fresh.Sections[0].State != domain.SectionDone {
		t.Fatalf("cancelled task = %+v", fresh)
	}
	if err := svc.CancelGeneration(ctx, start.Task.ID); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("second cancel = %v, want ErrIllegalTransition", err)
	}
	if _, err := svc.ResumeGeneration(ctx, start.Task.ID); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("resume cancelled task = %v, want ErrIllegalTransition", err)
	}
	releaseBlockedProvider(t, provider)
}

// Seam 1: pause returns the drafting section to queued durably; resuming from
// a fresh service and store redrafts that section (not a finished one) and
// completes the report.
func TestSeam1LongFormPausePersistsResetAndResume(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	bodies := map[int]string{1: "one", 2: "two", 3: "three"}
	first := newReportProvider(bodies, 2)
	svc, _ := stateTestService(t, path, first)
	start, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Quarterly report", Outline: reportOutline(),
		BudgetTokens: 20_000, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := svc.ApproveOutline(ctx, start.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	waitForBlockedSection(t, first, 2)
	if err := svc.PauseGeneration(ctx, start.Task.ID); err != nil {
		t.Fatalf("PauseGeneration: %v", err)
	}
	// The cancelled drafting goroutine finishes its run writes asynchronously.
	// Drain its terminal event first so the fresh handle's resume does not
	// contend for the write lock on the same file (SQLITE_BUSY).
	drainGeneration(t, approved)

	// Fresh process: a new SQLite handle and a new service see the persisted
	// reset, not the in-memory task the old goroutine still holds.
	db2, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db2.Close()
	store2 := repositories.New(db2)
	second := newReportProvider(bodies, 0)
	svc2 := appsvc.New(store2, appsvc.Config{
		Provider: second, DefaultModel: "gpt-test", NewID: newIDGenerator(), CoalesceSize: 32,
	})
	paused, err := store2.GetGenerationTask(ctx, start.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != domain.GenerationPaused || paused.Sections[1].State != domain.SectionQueued {
		t.Fatalf("paused task after restart = %+v", paused)
	}
	resumed, err := svc2.ResumeGeneration(ctx, start.Task.ID)
	if err != nil {
		t.Fatalf("ResumeGeneration: %v", err)
	}
	drainGeneration(t, resumed)
	final, err := store2.GetGenerationTask(ctx, start.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != domain.GenerationCompleted {
		t.Fatalf("final status = %q, want completed", final.Status)
	}
	for i, section := range final.Sections {
		if section.State != domain.SectionDone || section.Content != bodies[i+1] {
			t.Fatalf("final section %d = %+v", section.Position, section)
		}
	}
	releaseBlockedProvider(t, first)
}

// Seam 1: budget exhaustion pauses the task through the same guarded boundary
// and leaves no drafting section behind.
func TestSeam1LongFormBudgetExhaustionPausesDurably(t *testing.T) {
	ctx := context.Background()
	svc, store := stateTestService(t, filepath.Join(t.TempDir(), "sasmita.db"), answerProvider{answer: "body"})
	start, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Tiny budget",
		Outline:      []domain.OutlineItem{{ID: "o1", Title: "Section", Requirements: "short"}},
		BudgetTokens: 1, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	handle, err := svc.ApproveOutline(ctx, start.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	drainGeneration(t, handle)
	task, err := store.GetGenerationTask(ctx, start.Task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.GenerationPaused {
		t.Fatalf("status after budget exhaustion = %q, want paused", task.Status)
	}
	for _, section := range task.Sections {
		if section.State == domain.SectionDrafting {
			t.Fatalf("section %d left drafting after budget pause", section.Position)
		}
	}
}

// Seam 1: section editing follows done -> approved -> done -> approved, and
// revision is refused before the outline is approved.
func TestSeam1LongFormSectionRevisionAndApprovalTransitions(t *testing.T) {
	ctx := context.Background()
	svc, store := editingTestService(t, &editingProvider{}, t.TempDir())
	taskID := draftOneSection(t, svc)
	section, err := store.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	sectionID := section.Sections[0].ID
	if _, err := svc.ApproveSection(ctx, taskID, sectionID, section.Sections[0].Revision); err != nil {
		t.Fatalf("ApproveSection: %v", err)
	}
	revised, err := svc.RegenerateSection(ctx, taskID, sectionID, section.Sections[0].Revision+1)
	if err != nil || revised.State != domain.SectionDone || revised.Version != 2 {
		t.Fatalf("RegenerateSection = %+v (err %v)", revised, err)
	}
	approved, err := svc.ApproveSection(ctx, taskID, sectionID, revised.Revision)
	if err != nil || approved.State != domain.SectionApproved {
		t.Fatalf("second ApproveSection = %+v (err %v)", approved, err)
	}
	reopened, err := store.GetGenerationTask(ctx, taskID)
	if err != nil || reopened.Sections[0].State != domain.SectionApproved {
		t.Fatalf("approval not durable: %+v (err %v)", reopened, err)
	}

	unapproved, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Not approved",
		Outline:      []domain.OutlineItem{{ID: "o1", Title: "Section"}},
		BudgetTokens: 10_000, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	queuedID := unapproved.Task.Sections[0].ID
	if _, err := svc.ApproveSection(ctx, unapproved.Task.ID, queuedID, 0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("approve queued section = %v, want ErrIllegalTransition", err)
	}
}
