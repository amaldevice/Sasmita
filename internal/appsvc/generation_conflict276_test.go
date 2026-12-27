package appsvc_test

// Ticket #276 (spec #266 bug 9): a section edit or approval carries the
// section version it read. If the version has moved on by the time the write
// lands, the write is rejected with a conflict error, the newer content stays
// intact, and the tokens the provider already spent are still recorded.

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// scriptedEditProvider answers the n-th Stream call from a script. Each entry
// has its own start and release gate so the test decides exactly when a
// provider turn returns: the n-th call closes started[n] and waits for
// release[n]. A turn that never gets a release is a test bug.
type scriptedEditProvider struct {
	mu       sync.Mutex
	calls    int
	started  []chan struct{}
	release  []chan struct{}
	texts    []string
	usages   []*model.Usage
	blocking bool
}

func newScriptedEditProvider(turns ...scriptedTurn) *scriptedEditProvider {
	p := &scriptedEditProvider{}
	for _, turn := range turns {
		p.started = append(p.started, make(chan struct{}))
		p.release = append(p.release, make(chan struct{}))
		p.texts = append(p.texts, turn.text)
		p.usages = append(p.usages, turn.usage)
	}
	return p
}

type scriptedTurn struct {
	text  string
	usage *model.Usage
}

func (p *scriptedEditProvider) Name() string { return "scripted-edit" }

func (p *scriptedEditProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	index := p.calls
	p.calls++
	p.mu.Unlock()
	if index >= len(p.texts) {
		return errors.New("scripted provider: unexpected call")
	}
	close(p.started[index])
	<-p.release[index]
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.texts[index] != "" {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: p.texts[index]})
	}
	if p.usages[index] != nil {
		emit(model.StreamEvent{Kind: model.EventUsage, Usage: p.usages[index]})
	}
	return nil
}

func (p *scriptedEditProvider) waitStarted(t *testing.T, index int) {
	t.Helper()
	select {
	case <-p.started[index]:
	case <-time.After(10 * time.Second):
		t.Fatalf("provider call %d never started", index)
	}
}

func (p *scriptedEditProvider) letGo(index int) {
	close(p.release[index])
}

// seedVersionedReportTask creates a paused, approved report with one finished
// section at version 1 and a finished run row so edit usage has a parent.
func seedVersionedReportTask(t *testing.T, store *repositories.Store, content string) {
	t.Helper()
	seedVersionedReportTaskWithPending(t, store, content, false)
}

// seedVersionedReportTaskWithPending optionally adds a second, queued section
// so a resumed run has work to do and a provider turn to hold.
func seedVersionedReportTaskWithPending(t *testing.T, store *repositories.Store, content string, pending bool) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	seedRun(t, store, "r-276", now)
	sections := []domain.ReportSection{{
		ID: "s-276", TaskID: "t-276", OutlineID: "o1", Position: 1, Title: "A",
		State: domain.SectionDone, Content: content, Version: 1,
		CreatedAt: now, UpdatedAt: now,
	}}
	if pending {
		sections = append(sections, domain.ReportSection{
			ID: "s-276-next", TaskID: "t-276", OutlineID: "o2", Position: 2, Title: "B",
			State: domain.SectionQueued, CreatedAt: now, UpdatedAt: now,
		})
	}
	task := &domain.GenerationTask{
		ID: "t-276", Title: "Laporan",
		Status: domain.GenerationPaused, OutlineApproved: true, BudgetTokens: 10000,
		CurrentRunID: "r-276",
		Outline:      []domain.OutlineItem{{ID: "o1", Title: "A"}, {ID: "o2", Title: "B"}},
		Sections:     sections,
		CreatedAt:    now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
}

// seedRun inserts a finished run row for edit-usage attribution.
func seedRun(t *testing.T, store *repositories.Store, id string, at time.Time) {
	t.Helper()
	if err := store.StartRetryTx(context.Background(), &domain.Run{
		ID: id, Status: domain.RunCompleted, ModelRef: "m", ProviderID: "p", StartedAt: at,
	}, at); err != nil {
		t.Fatal(err)
	}
}

// sectionRevision reads the section's current revision from the store so a
// test can echo back the revision it read, like the renderer does.
func sectionRevision(t *testing.T, store *repositories.Store, taskID, sectionID string) int {
	t.Helper()
	task, err := store.GetGenerationTask(context.Background(), taskID)
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range task.Sections {
		if section.ID == sectionID {
			return section.Revision
		}
	}
	t.Fatalf("section %s not found in task %s", sectionID, taskID)
	return 0
}

func TestStaleContinueRejectedAfterRewrite(t *testing.T) {
	ctx := context.Background()
	p := newScriptedEditProvider(scriptedTurn{
		text:  "lanjutan model.",
		usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 7, OutputTokens: 3},
	})
	store, svc, _ := newReportUXTestService(t, p)
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	// Continue reads version 1, then waits on the model.
	continueErr := make(chan error, 1)
	go func() {
		_, err := svc.ContinueSection(ctx, "t-276", "s-276", "tambah detail", rev)
		continueErr <- err
	}()
	p.waitStarted(t, 0)

	// The writer rewrites the section from the same version while Continue waits.
	rewritten, err := svc.RewriteSelection(ctx, "t-276", "s-276", "pertama", "pertama (diedit)", rev)
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	if rewritten.Content != "paragraf pertama (diedit)." {
		t.Fatalf("rewritten content = %q", rewritten.Content)
	}

	// The model finishes; Continue must be rejected, not overwrite the edit.
	p.letGo(0)
	err = <-continueErr
	if !errors.Is(err, domain.ErrSectionConflict) {
		t.Fatalf("ContinueSection after concurrent rewrite err = %v, want ErrSectionConflict", err)
	}
	final, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Content != "paragraf pertama (diedit)." {
		t.Fatalf("section content = %q, want writer's rewrite intact", final.Sections[0].Content)
	}
	if final.Sections[0].Version != rewritten.Version {
		t.Fatalf("section version = %d, want %d", final.Sections[0].Version, rewritten.Version)
	}
}

func TestStaleRegenerateRejectedAfterRewrite(t *testing.T) {
	ctx := context.Background()
	p := newScriptedEditProvider(scriptedTurn{
		text:  "regenerasi model.",
		usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 4, OutputTokens: 6},
	})
	store, svc, _ := newReportUXTestService(t, p)
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	regenErr := make(chan error, 1)
	go func() {
		_, err := svc.RegenerateSection(ctx, "t-276", "s-276", rev)
		regenErr <- err
	}()
	p.waitStarted(t, 0)

	rewritten, err := svc.RewriteSelection(ctx, "t-276", "s-276", "pertama", "pertama (diedit)", rev)
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}

	p.letGo(0)
	err = <-regenErr
	if !errors.Is(err, domain.ErrSectionConflict) {
		t.Fatalf("RegenerateSection after concurrent rewrite err = %v, want ErrSectionConflict", err)
	}
	final, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Content != "paragraf pertama (diedit)." {
		t.Fatalf("section content = %q, want writer's rewrite intact", final.Sections[0].Content)
	}
	if final.Sections[0].Version != rewritten.Version {
		t.Fatalf("section version = %d, want %d", final.Sections[0].Version, rewritten.Version)
	}
}

func TestTwoRewritesFromSameVersionOneConflicts(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	// Both rewrites read the same revision before either writes; the barrier
	// releases them together so the version check is what decides the winner.
	gate := make(chan struct{})
	results := make(chan error, 2)
	for _, replacement := range []string{"satu", "dua"} {
		go func(newText string) {
			<-gate
			_, err := svc.RewriteSelection(ctx, "t-276", "s-276", "pertama", newText, rev)
			results <- err
		}(replacement)
	}
	close(gate)
	var ok, conflict int
	for i := 0; i < 2; i++ {
		err := <-results
		switch {
		case err == nil:
			ok++
		case errors.Is(err, domain.ErrSectionConflict):
			conflict++
		default:
			t.Fatalf("unexpected rewrite error: %v", err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("two rewrites from one version: ok=%d conflict=%d, want 1/1", ok, conflict)
	}
	final, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Version != 2 {
		t.Fatalf("section version = %d, want 2 (only one rewrite applied)", final.Sections[0].Version)
	}
}

func TestStaleApprovalRejectedAndKeepsNewContent(t *testing.T) {
	ctx := context.Background()
	p := newScriptedEditProvider(scriptedTurn{text: "lanjutan model."})
	store, svc, _ := newReportUXTestService(t, p)
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	// A Continue reads revision 0 and waits on the model.
	editErr := make(chan error, 1)
	go func() {
		_, err := svc.ContinueSection(ctx, "t-276", "s-276", "tambah", rev)
		editErr <- err
	}()
	p.waitStarted(t, 0)

	// The writer approves the version they saw while the model works.
	approved, err := svc.ApproveSection(ctx, "t-276", "s-276", rev)
	if err != nil {
		t.Fatalf("ApproveSection: %v", err)
	}
	if approved.State != domain.SectionApproved {
		t.Fatalf("approved state = %v", approved.State)
	}

	// The model finishes with a stale revision: the approval must stand and
	// the older content must not come back.
	p.letGo(0)
	if err := <-editErr; !errors.Is(err, domain.ErrSectionConflict) {
		t.Fatalf("ContinueSection after approval err = %v, want ErrSectionConflict", err)
	}
	final, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Content != "paragraf pertama." {
		t.Fatalf("section content = %q, want approved content intact", final.Sections[0].Content)
	}
	if final.Sections[0].State != domain.SectionApproved || final.Sections[0].Revision != approved.Revision {
		t.Fatalf("section = %+v, want approved at revision %d", final.Sections[0], approved.Revision)
	}
	// Approving the same revision twice is a no-op state change, not a conflict.
	if _, err := svc.ApproveSection(ctx, "t-276", "s-276", approved.Revision); err != nil {
		t.Fatalf("second ApproveSection at latest revision: %v", err)
	}
}

// #276: an approval that carries a stale revision is rejected with
// ErrSectionConflict and the newer content stays intact. This is the
// approval path the renderer drives (desktop/shell pass the revision through).
func TestStaleApprovalFromClientRejectedAndKeepsNewContent(t *testing.T) {
	ctx := context.Background()
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	// Another writer moves the section to the next revision.
	rewritten, err := svc.RewriteSelection(ctx, "t-276", "s-276", "pertama", "pertama (diedit)", rev)
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	// The writer's stale approval (the revision they read before the rewrite)
	// must be rejected, not silently applied over the newer content.
	if _, err := svc.ApproveSection(ctx, "t-276", "s-276", rev); !errors.Is(err, domain.ErrSectionConflict) {
		t.Fatalf("stale ApproveSection err = %v, want ErrSectionConflict", err)
	}
	final, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Content != "paragraf pertama (diedit)." {
		t.Fatalf("section content = %q, want newer content intact", final.Sections[0].Content)
	}
	if final.Sections[0].State != domain.SectionDone {
		t.Fatalf("section state = %v, want done (stale approval must not apply)", final.Sections[0].State)
	}
	if final.Sections[0].Revision != rewritten.Revision {
		t.Fatalf("section revision = %d, want %d", final.Sections[0].Revision, rewritten.Revision)
	}
}

func TestResumeDuringEditRejectsEditAndKeepsSection(t *testing.T) {
	ctx := context.Background()
	p := newScriptedEditProvider(scriptedTurn{text: "lanjutan model."}, scriptedTurn{text: "draf baru."})
	store, svc, _ := newReportUXTestService(t, p)
	seedVersionedReportTaskWithPending(t, store, "paragraf pertama.", true)
	rev := sectionRevision(t, store, "t-276", "s-276")

	// Continue reads revision 0 and waits on the model.
	editErr := make(chan error, 1)
	go func() {
		_, err := svc.ContinueSection(ctx, "t-276", "s-276", "tambah", rev)
		editErr <- err
	}()
	p.waitStarted(t, 0)

	// The writer resumes the report while the edit waits on the model. The
	// resumed drafting run owns the section, so the edit must be rejected.
	handle, err := svc.ResumeGeneration(ctx, "t-276")
	if err != nil {
		t.Fatalf("ResumeGeneration: %v", err)
	}
	// The resumed run drafts the queued section; wait for its turn. The edit's
	// model turn is released while the run is still drafting, so the edit
	// must be rejected because the task is owned by the run.
	p.waitStarted(t, 1)
	p.letGo(0)
	if err := <-editErr; err == nil {
		t.Fatal("ContinueSection succeeded during resume, want conflict or transition error")
	} else if !errors.Is(err, domain.ErrSectionConflict) && !errors.Is(err, domain.ErrIllegalTransition) {
		t.Fatalf("ContinueSection during resume err = %v, want conflict/transition", err)
	}
	// The resumed run then finishes its own draft.
	p.letGo(1)
	waitForTaskStatus(t, svc, "t-276", domain.GenerationCompleted)
	_ = handle
	final, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(final.Sections[0].Content, "lanjutan model") {
		t.Fatalf("section content = %q, resumed edit leaked into section", final.Sections[0].Content)
	}
	if final.Sections[0].Content != "paragraf pertama." {
		t.Fatalf("edited section content = %q, want it unchanged by the rejected edit", final.Sections[0].Content)
	}
	if final.Sections[1].Content != "draf baru." {
		t.Fatalf("pending section content = %q, want the resumed run's draft intact", final.Sections[1].Content)
	}
}

func TestRejectedEditStillRecordsTokens(t *testing.T) {
	ctx := context.Background()
	p := newScriptedEditProvider(
		scriptedTurn{text: "lanjutan model.", usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 11, OutputTokens: 9}},
	)
	store, svc, _ := newReportUXTestService(t, p)
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	editErr := make(chan error, 1)
	go func() {
		_, err := svc.ContinueSection(ctx, "t-276", "s-276", "tambah", rev)
		editErr <- err
	}()
	p.waitStarted(t, 0)

	if _, err := svc.RewriteSelection(ctx, "t-276", "s-276", "pertama", "pertama (diedit)", rev); err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	p.letGo(0)
	if err := <-editErr; !errors.Is(err, domain.ErrSectionConflict) {
		t.Fatalf("ContinueSection err = %v, want ErrSectionConflict", err)
	}

	// Tokens from the rejected model turn are still recorded.
	rows, err := store.ListUsage(ctx, "r-276")
	if err != nil {
		t.Fatal(err)
	}
	var in, out int64
	for _, row := range rows {
		in += row.InputTokens
		out += row.OutputTokens
	}
	if in != 11 || out != 9 {
		t.Fatalf("usage rows = %+v, want rejected turn's 11 in / 9 out recorded", rows)
	}
	task, err := store.GetGenerationTask(ctx, "t-276")
	if err != nil {
		t.Fatal(err)
	}
	if task.UsedTokens != 20 {
		t.Fatalf("used tokens = %d, want 20 from the rejected turn", task.UsedTokens)
	}
}

func TestRetryFromLatestVersionSucceeds(t *testing.T) {
	ctx := context.Background()
	p := newScriptedEditProvider(
		scriptedTurn{text: "lanjutan model.", usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 1, OutputTokens: 1}},
	)
	store, svc, _ := newReportUXTestService(t, p)
	seedVersionedReportTask(t, store, "paragraf pertama.")
	rev := sectionRevision(t, store, "t-276", "s-276")

	editErr := make(chan error, 1)
	go func() {
		_, err := svc.ContinueSection(ctx, "t-276", "s-276", "tambah", rev)
		editErr <- err
	}()
	p.waitStarted(t, 0)
	rewritten, err := svc.RewriteSelection(ctx, "t-276", "s-276", "pertama", "pertama (diedit)", rev)
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	p.letGo(0)
	if err := <-editErr; !errors.Is(err, domain.ErrSectionConflict) {
		t.Fatalf("ContinueSection err = %v, want ErrSectionConflict", err)
	}
	// A fresh action reads the newest version and succeeds.
	approved, err := svc.ApproveSection(ctx, "t-276", "s-276", rewritten.Revision)
	if err != nil {
		t.Fatalf("ApproveSection at latest version %d: %v", rewritten.Version, err)
	}
	if approved.State != domain.SectionApproved || approved.Content != "paragraf pertama (diedit)." {
		t.Fatalf("approved = %+v", approved)
	}
}
