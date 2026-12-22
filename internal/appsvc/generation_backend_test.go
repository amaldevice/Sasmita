package appsvc_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// scriptReportProvider is a deterministic stand-in for an LLM: it streams one
// fixed text delta (plus an optional usage event) and never touches network.
type scriptReportProvider struct {
	text  string
	usage *model.Usage
}

func (p scriptReportProvider) Name() string { return "script-report" }

func (p scriptReportProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	if p.text != "" {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: p.text})
	}
	if p.usage != nil {
		emit(model.StreamEvent{Kind: model.EventUsage, Usage: p.usage})
	}
	return nil
}

func newReportTestService(t *testing.T, provider model.ModelProvider) (*repositories.Store, *appsvc.Service) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	n := 0
	svc := appsvc.New(store, appsvc.Config{
		Provider: provider,
		Now:      func() time.Time { return now },
		NewID:    func() string { n++; return "id-" + time.Now().Format("150405.000000000") + string(rune('0'+n)) },
	})
	return store, svc
}

func waitForTaskStatus(t *testing.T, svc *appsvc.Service, taskID string, want ...domain.GenerationStatus) *domain.GenerationTask {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := svc.GetGenerationTask(context.Background(), taskID)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range want {
			if got.Status == s {
				return got
			}
		}
		if got.Status == domain.GenerationFailed {
			t.Fatalf("task failed while waiting for %v (continuity=%q)", want, got.ContinuitySummary)
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %v, last status = %v", want, got.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func newReportTestServiceWithArtifacts(t *testing.T, provider model.ModelProvider) (*repositories.Store, *appsvc.Service) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	n := 0
	svc := appsvc.New(store, appsvc.Config{
		Provider:  provider,
		Artifacts: &artifacts.Service{Store: artifacts.NewStore(t.TempDir())},
		Now:       func() time.Time { return now },
		NewID:     func() string { n++; return "id-" + time.Now().Format("150405.000000000") + string(rune('0'+n)) },
	})
	return store, svc
}

// gateReportProvider answers the first stream immediately and holds every
// later stream open until the test releases it, so a concurrent Report write
// can land between an edit's load and its persist.
type gateReportProvider struct {
	mu            sync.Mutex
	calls         int
	secondStarted chan struct{}
	secondRelease chan struct{}
	once          sync.Once
	text          string
}

func (p *gateReportProvider) Name() string { return "gate-report" }

func (p *gateReportProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	if n > 1 {
		p.once.Do(func() { close(p.secondStarted) })
		<-p.secondRelease
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	if p.text != "" {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: p.text})
	}
	return nil
}

func waitForRunStatus(t *testing.T, store *repositories.Store, runID string, want ...domain.RunStatus) domain.Run {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		got, err := store.GetRun(context.Background(), runID)
		if err != nil {
			t.Fatal(err)
		}
		for _, s := range want {
			if got.Status == s {
				return *got
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for run %v, last status = %v", want, got.Status)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// blockingReportProvider holds the provider stream open until the test
// releases it, so pause/cancel can land mid-draft deterministically.
type blockingReportProvider struct {
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

func (p *blockingReportProvider) Name() string { return "blocking-report" }

func (p *blockingReportProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.once.Do(func() { close(p.started) })
	<-p.release
	if err := ctx.Err(); err != nil {
		return err
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "section body"})
	return nil
}

func startBlockingReport(t *testing.T, svc *appsvc.Service, p *blockingReportProvider) (string, string) {
	t.Helper()
	handle, err := svc.StartGeneration(context.Background(), domain.StartGenerationRequest{
		Title:   "Blocking",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	gen, err := svc.ApproveOutline(context.Background(), handle.Task.ID)
	if err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	select {
	case <-p.started:
	case <-time.After(10 * time.Second):
		t.Fatal("provider stream never started")
	}
	return handle.Task.ID, gen.RunID
}

// Seam: pausing mid-draft settles the task before cancelling the run, so the
// run ends cancelled (never failed) and the task stays paused with no error.
func TestGenerationPauseMidRunIsCleanStop(t *testing.T) {
	p := &blockingReportProvider{started: make(chan struct{}), release: make(chan struct{})}
	store, svc := newReportTestService(t, p)
	taskID, runID := startBlockingReport(t, svc, p)
	if err := svc.PauseGeneration(context.Background(), taskID); err != nil {
		t.Fatalf("PauseGeneration: %v", err)
	}
	close(p.release)
	final := waitForTaskStatus(t, svc, taskID, domain.GenerationPaused)
	if len(final.Sections) != 1 || final.Sections[0].State != domain.SectionQueued {
		t.Fatalf("in-flight section = %+v, want reset to queued", final.Sections)
	}
	run := waitForRunStatus(t, store, runID, domain.RunCancelled, domain.RunCompleted)
	if run.Status != domain.RunCancelled {
		t.Fatalf("run status = %v, want cancelled", run.Status)
	}
}

// Seam: cancelling mid-draft reports "report cancelled" (not "report paused")
// on the terminal run.cancelled event.
func TestGenerationCancelMidRunSaysCancelled(t *testing.T) {
	p := &blockingReportProvider{started: make(chan struct{}), release: make(chan struct{})}
	store, svc := newReportTestService(t, p)
	ctx := context.Background()
	taskID, runID := startBlockingReport(t, svc, p)
	if err := svc.CancelGeneration(ctx, taskID); err != nil {
		t.Fatalf("CancelGeneration: %v", err)
	}
	close(p.release)
	waitForTaskStatus(t, svc, taskID, domain.GenerationCancelled)
	waitForRunStatus(t, store, runID, domain.RunCancelled, domain.RunCompleted)
	events, err := store.ListRunEvents(ctx, runID)
	if err != nil {
		t.Fatal(err)
	}
	for _, ev := range events {
		if ev.Type != domain.EventRunCancelled {
			continue
		}
		var payload struct {
			Message string `json:"message"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.Message != "report cancelled" {
			t.Fatalf("run.cancelled message = %q, want %q", payload.Message, "report cancelled")
		}
		return
	}
	t.Fatal("no run.cancelled event found")
}

// Seam: StartGeneration normalizes outline IDs so empty or duplicated caller
// IDs become unique o{i+1} defaults instead of breaking continuity tracking.
func TestGenerationOutlineIDsNormalized(t *testing.T) {
	_, svc := newReportTestService(t, scriptReportProvider{})
	handle, err := svc.StartGeneration(context.Background(), domain.StartGenerationRequest{
		Title: "IDs",
		Outline: []domain.OutlineItem{
			{ID: "", Title: "A"},
			{ID: "o1", Title: "B"},
			{ID: "o1", Title: "C"},
		},
		ModelRef: "m",
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	ids := map[string]bool{}
	for i, item := range handle.Task.Outline {
		if item.ID == "" {
			t.Fatalf("outline[%d] has empty ID: %+v", i, handle.Task.Outline)
		}
		if ids[item.ID] {
			t.Fatalf("duplicate outline ID %q: %+v", item.ID, handle.Task.Outline)
		}
		ids[item.ID] = true
	}
	if len(handle.Task.Sections) != 3 {
		t.Fatalf("sections = %d, want 3", len(handle.Task.Sections))
	}
	for i, section := range handle.Task.Sections {
		if section.OutlineID != handle.Task.Outline[i].ID {
			t.Fatalf("section[%d].OutlineID = %q, want %q", i, section.OutlineID, handle.Task.Outline[i].ID)
		}
	}
}

// Seam: StartGeneration honors ModeID and defaults to penulisan only when
// empty; the drafting run inherits the task's mode.
func TestGenerationModeIDHonored(t *testing.T) {
	store, svc := newReportTestService(t, scriptReportProvider{text: "body text"})
	ctx := context.Background()

	custom, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Custom mode",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		ModeID:  "menyusun",
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if custom.Task.ModeID != "menyusun" {
		t.Fatalf("task.ModeID = %q, want menyusun", custom.Task.ModeID)
	}
	approved, err := svc.ApproveOutline(ctx, custom.Task.ID)
	if err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	run, err := store.GetRun(ctx, approved.RunID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if run.ModeID != "menyusun" {
		t.Fatalf("run.ModeID = %q, want menyusun", run.ModeID)
	}
	waitForTaskStatus(t, svc, custom.Task.ID, domain.GenerationCompleted)

	def, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Default mode",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if def.Task.ModeID != modes.ModePenulisan {
		t.Fatalf("task.ModeID = %q, want %q", def.Task.ModeID, modes.ModePenulisan)
	}
}

// Seam: generateOutline tolerates prose after the JSON array, including
// trailing bracketed references like [1], instead of slicing to LastIndex.
func TestGenerationOutlineToleratesTrailingProse(t *testing.T) {
	_, svc := newReportTestService(t, scriptReportProvider{
		text: `[{"id":"","title":"Intro","requirements":"set context"}] See [1] for notes.`,
	})
	handle, err := svc.StartGeneration(context.Background(), domain.StartGenerationRequest{
		Title:  "Outline",
		Prompt: "write about_reports",
	})
	if err != nil {
		t.Fatalf("StartGeneration(prompt-only): %v", err)
	}
	if len(handle.Task.Outline) != 1 || handle.Task.Outline[0].ID == "" {
		t.Fatalf("outline = %+v, want one item with a default ID", handle.Task.Outline)
	}
	if handle.Task.Outline[0].Title != "Intro" {
		t.Fatalf("outline title = %q, want Intro", handle.Task.Outline[0].Title)
	}
}

// Seam: an empty model section is rejected before artifact creation instead of
// being committed as a done-but-empty section when Artifacts is nil.
func TestGenerationEmptySectionRejected(t *testing.T) {
	_, svc := newReportTestService(t, scriptReportProvider{text: ""})
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Empty",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if _, err := svc.ApproveOutline(ctx, handle.Task.ID); err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	done := waitForTaskStatus(t, svc, handle.Task.ID, domain.GenerationFailed, domain.GenerationCompleted)
	if done.Status != domain.GenerationFailed {
		t.Fatalf("status = %v, want failed for empty model output", done.Status)
	}
	for _, section := range done.Sections {
		if section.State == domain.SectionDone && section.Content == "" {
			t.Fatalf("empty section committed as done: %+v", section)
		}
	}
}

// Seam: section edits are rejected while the task is drafting. An edit that
// raced executeGeneration would corrupt task progress and artifact history.
func TestGenerationEditRejectedWhileDrafting(t *testing.T) {
	store, svc := newReportTestService(t, scriptReportProvider{text: "fresh"})
	ctx := context.Background()
	now := time.Now()
	task := &domain.GenerationTask{
		ID: "t-drafting", Title: "Drafting",
		Status: domain.GenerationDrafting, OutlineApproved: true, BudgetTokens: 1000,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections: []domain.ReportSection{{
			ID: "s-draft", TaskID: "t-drafting", OutlineID: "o1", Position: 1, Title: "A",
			State: domain.SectionDone, Content: "done body", CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.RegenerateSection(ctx, "t-drafting", "s-draft", 0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("RegenerateSection while drafting err = %v, want ErrIllegalTransition", err)
	}
	if _, err := svc.ContinueSection(ctx, "t-drafting", "s-draft", "more", 0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("ContinueSection while drafting err = %v, want ErrIllegalTransition", err)
	}
	if _, err := svc.RewriteSelection(ctx, "t-drafting", "s-draft", "done", "new", 0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("RewriteSelection while drafting err = %v, want ErrIllegalTransition", err)
	}
	if _, err := svc.ApproveSection(ctx, "t-drafting", "s-draft", 0); !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("ApproveSection while drafting err = %v, want ErrIllegalTransition", err)
	}
}

// Seam: an edit that loads its task snapshot before a concurrent ExportReport
// must not erase the export marker when it persists. The edit commits
// against a freshly reloaded task instead of its stale snapshot.
func TestGenerationEditPreservesConcurrentExport(t *testing.T) {
	p := &gateReportProvider{
		secondStarted: make(chan struct{}),
		secondRelease: make(chan struct{}),
		text:          "revised body",
	}
	_, svc := newReportTestServiceWithArtifacts(t, p)
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Race",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if _, err := svc.ApproveOutline(ctx, handle.Task.ID); err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	taskID := handle.Task.ID
	sectionID := handle.Task.Sections[0].ID
	done := waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)
	if done.Sections[0].ArtifactID == "" {
		t.Fatal("completed section has no artifact")
	}
	revision := done.Sections[0].Revision

	// The edit loads its snapshot first, then blocks inside the LLM call.
	errCh := make(chan error, 1)
	go func() {
		_, err := svc.RegenerateSection(ctx, taskID, sectionID, revision)
		errCh <- err
	}()
	select {
	case <-p.secondStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("edit never reached the provider")
	}

	// The export commits while the edit is still drafting.
	first, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("ExportReport: %v", err)
	}
	close(p.secondRelease)
	if err := <-errCh; err != nil {
		t.Fatalf("RegenerateSection: %v", err)
	}

	final, err := svc.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Content != "revised body" {
		t.Fatalf("section content = %q, want revised body", final.Sections[0].Content)
	}
	marker := "export:" + first.ArtifactID
	found := false
	for _, id := range final.ArtifactIDs {
		if id == marker {
			found = true
		}
	}
	if !found {
		t.Fatalf("export marker %q lost by concurrent edit: %v", marker, final.ArtifactIDs)
	}
}

// Seam: a second export appends a version to the stable export artifact
// instead of creating a duplicate artifact, even after an edit lands in
// between (R-06: stale snapshots used to erase the marker and fork).
func TestGenerationSecondExportVersionsSameArtifact(t *testing.T) {
	p := &gateReportProvider{
		secondStarted: make(chan struct{}),
		secondRelease: make(chan struct{}),
		text:          "revised body",
	}
	_, svc := newReportTestServiceWithArtifacts(t, p)
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Versions",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if _, err := svc.ApproveOutline(ctx, handle.Task.ID); err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	taskID := handle.Task.ID
	sectionID := handle.Task.Sections[0].ID
	completed := waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)

	first, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("ExportReport(1): %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("first export version = %d, want 1", first.Version)
	}

	errCh := make(chan error, 1)
	go func() {
		_, err := svc.RegenerateSection(ctx, taskID, sectionID, completed.Sections[0].Revision)
		errCh <- err
	}()
	select {
	case <-p.secondStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("edit never reached the provider")
	}
	close(p.secondRelease)
	if err := <-errCh; err != nil {
		t.Fatalf("RegenerateSection: %v", err)
	}

	second, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("ExportReport(2): %v", err)
	}
	if second.ArtifactID != first.ArtifactID {
		t.Fatalf("second export forked artifact %q, want version of %q", second.ArtifactID, first.ArtifactID)
	}
	if second.Version != first.Version+1 {
		t.Fatalf("second export version = %d, want %d", second.Version, first.Version+1)
	}
	final, err := svc.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	markers := 0
	for _, id := range final.ArtifactIDs {
		if id == "export:"+first.ArtifactID {
			markers++
		}
	}
	if markers != 1 {
		t.Fatalf("export markers = %d, want exactly 1: %v", markers, final.ArtifactIDs)
	}
}
