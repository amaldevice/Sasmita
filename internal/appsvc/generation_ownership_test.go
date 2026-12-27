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

// gatedCallProvider holds every Stream call on its own gate, in call order.
// After release it ignores context cancellation (a slow provider that has
// not noticed Pause yet) and either emits its scripted text or returns its
// scripted error. Call order is deterministic in these tests: the first
// drafting run is always call 0, the resumed run is call 1.
type gatedCallProvider struct {
	mu      sync.Mutex
	calls   int
	started []chan struct{}
	release []chan struct{}
	texts   []string
	errs    []error
}

func newGatedCallProvider(texts []string, errs []error) *gatedCallProvider {
	p := &gatedCallProvider{texts: texts, errs: errs}
	for range texts {
		p.started = append(p.started, make(chan struct{}))
		p.release = append(p.release, make(chan struct{}))
	}
	return p
}

func (p *gatedCallProvider) Name() string { return "gated-call-report" }

func (p *gatedCallProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	n := p.calls
	p.calls++
	p.mu.Unlock()
	if n >= len(p.started) {
		return errors.New("unexpected provider call")
	}
	close(p.started[n])
	<-p.release[n]
	if p.errs[n] != nil {
		return p.errs[n]
	}
	if p.texts[n] != "" {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: p.texts[n]})
	}
	return nil
}

func (p *gatedCallProvider) waitStarted(t *testing.T, call int) {
	t.Helper()
	select {
	case <-p.started[call]:
	case <-time.After(10 * time.Second):
		t.Fatalf("provider call %d never started", call)
	}
}

// startGatedReport starts a one-section report, pauses run 1 while its
// provider is gated, resumes (run 2 begins drafting the same section), and
// returns with run 2 blocked in its own provider call. Releasing call 0
// then lets the stale run finish late, exactly the Pause->Resume race.
func startGatedReport(t *testing.T, svc *appsvc.Service, p *gatedCallProvider) (taskID, oldRunID, newRunID string) {
	t.Helper()
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Ownership",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	taskID = handle.Task.ID
	first, err := svc.ApproveOutline(ctx, taskID)
	if err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	oldRunID = first.RunID
	p.waitStarted(t, 0)

	if err := svc.PauseGeneration(ctx, taskID); err != nil {
		t.Fatalf("PauseGeneration: %v", err)
	}
	second, err := svc.ResumeGeneration(ctx, taskID)
	if err != nil {
		t.Fatalf("ResumeGeneration: %v", err)
	}
	newRunID = second.RunID
	// The resumed run has marked its section drafting before calling the
	// provider, so started[1] proves run 2 owns the drafting section.
	p.waitStarted(t, 1)
	return taskID, oldRunID, newRunID
}

func assertNewRunStillDrafting(t *testing.T, svc *appsvc.Service, taskID, newRunID string) {
	t.Helper()
	task, err := svc.GetGenerationTask(context.Background(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	if task.Status != domain.GenerationDrafting {
		t.Fatalf("task status = %v, want drafting under resumed run", task.Status)
	}
	if task.CurrentRunID != newRunID {
		t.Fatalf("task current run = %q, want resumed run %q", task.CurrentRunID, newRunID)
	}
	if len(task.Sections) != 1 || task.Sections[0].State != domain.SectionDrafting {
		t.Fatalf("sections = %+v, want the resumed run's section still drafting", task.Sections)
	}
}

// Seam (bug 3): provider run lama ditahan gate, Pause, Resume, run baru
// drafting, lepas run lama, lepas run baru -> Report selesai, run lama
// cancelled dan tidak me-reset section milik run baru.
func TestGenerationStaleRunCannotResetResumedSection(t *testing.T) {
	p := newGatedCallProvider([]string{"old body", "new body"}, []error{nil, nil})
	store, svc := newReportTestService(t, p)
	taskID, oldRunID, newRunID := startGatedReport(t, svc, p)

	close(p.release[0])
	waitForRunStatus(t, store, oldRunID, domain.RunCancelled)
	assertNewRunStillDrafting(t, svc, taskID, newRunID)

	close(p.release[1])
	done := waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)
	if done.Sections[0].State != domain.SectionDone || done.Sections[0].Content != "new body" {
		t.Fatalf("section = %+v, want done with the resumed run's body", done.Sections[0])
	}
	if run := waitForRunStatus(t, store, newRunID, domain.RunCompleted); run.Status != domain.RunCompleted {
		t.Fatalf("resumed run status = %v, want completed", run.Status)
	}
	if run, err := store.GetRun(context.Background(), oldRunID); err != nil || run.Status != domain.RunCancelled {
		t.Fatalf("stale run = %+v (err %v), want cancelled", run, err)
	}
}

// Seam (bug 4): run lama error setelah run baru aktif -> task dan section
// run baru tidak berubah, run lama cancelled, Report selesai oleh run baru.
//
// Catatan kejujuran: lewat Seam publik, jalur provider-error sesudah
// streaming saat ini didahului cek ctx/live-task di executeGeneration, jadi
// pada kode lama kegagalan ini bermanifestasi lewat cabang reset + commit
// yang ditolak lalu failGeneration. Guard failGeneration di tingkat
// repository (run.ID sendiri, bukan CurrentRunID) ditest terpisah di
// repositories/generation_ownership_test.go.
func TestGenerationStaleRunErrorCannotFailResumedTask(t *testing.T) {
	p := newGatedCallProvider([]string{"", "new body"}, []error{errors.New("stale provider boom"), nil})
	store, svc := newReportTestService(t, p)
	taskID, oldRunID, newRunID := startGatedReport(t, svc, p)

	close(p.release[0])
	waitForRunStatus(t, store, oldRunID, domain.RunCancelled)
	assertNewRunStillDrafting(t, svc, taskID, newRunID)

	close(p.release[1])
	done := waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)
	if done.Sections[0].Content != "new body" {
		t.Fatalf("section content = %q, want resumed run's body", done.Sections[0].Content)
	}
	if run, err := store.GetRun(context.Background(), oldRunID); err != nil || run.Status != domain.RunCancelled {
		t.Fatalf("stale run = %+v (err %v), want cancelled", run, err)
	}
}
