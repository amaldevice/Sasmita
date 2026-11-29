package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// sectionPosition reads the public active-context shape: each section request
// carries a plain "GENERATE SECTION N:" instruction built from the outline.
func sectionPosition(req model.StreamRequest) int {
	if len(req.Messages) == 0 {
		return 0
	}
	text := req.Messages[len(req.Messages)-1].Content
	const prefix = "GENERATE SECTION "
	i := strings.Index(text, prefix)
	if i < 0 {
		return 0
	}
	fields := strings.Fields(text[i+len(prefix):])
	if len(fields) == 0 {
		return 0
	}
	n, err := strconv.Atoi(strings.TrimSuffix(fields[0], ":"))
	if err != nil {
		return 0
	}
	return n
}

// reportProvider is a scripted fake model. It answers section turns with their
// body and, for the blocked section, emits a partial delta and then waits until
// the test releases it (modelling a process that disappears mid-section).
type reportProvider struct {
	bodies  map[int]string
	blockAt int
	started chan int
	proceed chan struct{}
	exited  chan struct{}
	once    sync.Once
	mu      sync.Mutex
	reqs    []model.StreamRequest
}

func newReportProvider(bodies map[int]string, blockAt int) *reportProvider {
	return &reportProvider{
		bodies: bodies, blockAt: blockAt,
		started: make(chan int, 4), proceed: make(chan struct{}), exited: make(chan struct{}),
	}
}

func (p *reportProvider) Name() string { return "report" }

func (p *reportProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	defer func() {
		if p.blockAt > 0 && sectionPosition(req) == p.blockAt {
			p.once.Do(func() { close(p.exited) })
		}
	}()
	pos := sectionPosition(req)
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	p.mu.Unlock()
	if pos == 0 {
		return errors.New("unexpected outline generation request")
	}
	body, ok := p.bodies[pos]
	if !ok {
		return fmt.Errorf("no scripted body for section %d", pos)
	}
	if pos == p.blockAt {
		emit(model.StreamEvent{Kind: model.EventTextDelta, Text: "partial "})
		p.started <- pos
		select {
		case <-p.proceed:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: body})
	emit(model.StreamEvent{Kind: model.EventUsage, Usage: &model.Usage{InputTokens: 100, OutputTokens: 50}})
	return nil
}

func (p *reportProvider) requests() []model.StreamRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]model.StreamRequest(nil), p.reqs...)
}

func sectionEvent(ev domain.RunEvent) (int, string, bool) {
	if ev.Type != domain.EventGenerationSection {
		return 0, "", false
	}
	var payload domain.GenerationSectionPayload
	if json.Unmarshal(ev.Payload, &payload) != nil {
		return 0, "", false
	}
	return payload.Position, string(payload.State), true
}

func drainGeneration(t *testing.T, h *appsvc.GenerationHandle) []domain.RunEvent {
	t.Helper()
	var out []domain.RunEvent
	deadline := time.After(5 * time.Second)
	for {
		select {
		case ev, ok := <-h.Events():
			if !ok {
				return out
			}
			out = append(out, ev)
		case <-deadline:
			t.Fatal("timed out waiting for terminal generation RunEvent")
		}
	}
}

func reportOutline() []domain.OutlineItem {
	return []domain.OutlineItem{
		{ID: "o1", Title: "Introduction", Requirements: "state the question"},
		{ID: "o2", Title: "Method", Requirements: "describe the approach"},
		{ID: "o3", Title: "Conclusion", Requirements: "summarise findings"},
	}
}

// Seam 1: interrupt a report mid-section, restart against the same SQLite file,
// recover the stale run, and resume at the next unfinished section with the
// completed section (its body and artifact ID) intact. The active context for
// the resumed section carries the outline, a continuity summary and references
// but not the earlier section's paragraphs.
func TestSeam1LongFormInterruptRestartResume(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "sasmita.db")
	bodies := map[int]string{1: "Section one final body.", 2: "Section two final body.", 3: "Section three final body."}
	first := newReportProvider(bodies, 2)
	svc, store := stateTestService(t, path, first)

	startHandle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Quarterly report", Prompt: "draft the report",
		Outline: reportOutline(), BudgetTokens: 20_000, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	task := startHandle.Task
	if task.ID == "" || task.Status != domain.GenerationAwaitingOutline || len(task.Sections) != 3 {
		t.Fatalf("created task = %+v", task)
	}
	for _, section := range task.Sections {
		if section.State != domain.SectionQueued {
			t.Fatalf("section %d = %q, want queued", section.Position, section.State)
		}
	}

	handle, err := svc.ApproveOutline(ctx, task.ID)
	if err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	select {
	case pos := <-first.started:
		if pos != 2 {
			t.Fatalf("blocked section = %d, want 2", pos)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("report never reached the blocked section")
	}

	// While the old process is stuck, the first section is already durable.
	before, err := store.GetGenerationTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if before.Sections[0].State != domain.SectionDone || before.Sections[0].Content != bodies[1] ||
		before.Sections[0].ArtifactID == "" {
		t.Fatalf("section 1 was not persisted before the interruption: %+v", before.Sections[0])
	}

	// Application restart: a fresh handle and a fresh service on the same file.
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
	recovered, err := svc2.RecoverStaleRuns(ctx)
	if err != nil {
		t.Fatalf("RecoverStaleRuns: %v", err)
	}
	found := false
	for _, run := range recovered {
		if run.ID == handle.RunID {
			found = true
		}
	}
	if !found {
		t.Fatalf("in-flight report run was not recovered: %+v", recovered)
	}

	paused, err := store2.GetGenerationTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if paused.Status != domain.GenerationPaused {
		t.Fatalf("task status after restart = %q, want paused", paused.Status)
	}
	if paused.Sections[0].State != domain.SectionDone || paused.Sections[0].Content != bodies[1] {
		t.Fatalf("completed section lost on restart: %+v", paused.Sections[0])
	}
	for _, section := range paused.Sections[1:] {
		if section.State != domain.SectionQueued {
			t.Fatalf("section %d after restart = %q, want queued", section.Position, section.State)
		}
	}

	resumed, err := svc2.ResumeGeneration(ctx, task.ID)
	if err != nil {
		t.Fatalf("ResumeGeneration: %v", err)
	}
	events := drainGeneration(t, resumed)
	seenDone := map[int]bool{}
	for _, ev := range events {
		if pos, state, ok := sectionEvent(ev); ok && state == string(domain.SectionDone) {
			seenDone[pos] = true
		}
	}
	if !seenDone[2] || !seenDone[3] {
		t.Fatalf("resume did not finish sections 2 and 3: %+v", seenDone)
	}

	final, err := store2.GetGenerationTask(ctx, task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Status != domain.GenerationCompleted {
		t.Fatalf("final task status = %q, want completed", final.Status)
	}
	if len(final.Sections) != 3 {
		t.Fatalf("final sections = %d, want 3", len(final.Sections))
	}
	for i, section := range final.Sections {
		if section.State != domain.SectionDone || section.Content != bodies[i+1] || section.ArtifactID == "" {
			t.Fatalf("final section %d = %+v", section.Position, section)
		}
	}

	// The resumed section's active context must be bounded: it holds the
	// outline, requirements, continuity summary and references, not the prior
	// section's paragraphs.
	var sectionTwoRequest string
	for _, req := range second.requests() {
		if sectionPosition(req) == 2 {
			sectionTwoRequest = req.Messages[len(req.Messages)-1].Content
		}
	}
	var allContext strings.Builder
	for _, req := range second.requests() {
		for _, msg := range req.Messages {
			allContext.WriteString(msg.Content)
		}
	}
	if !strings.Contains(allContext.String(), "Introduction") ||
		!strings.Contains(allContext.String(), "continuity summary") ||
		!strings.Contains(allContext.String(), "selected references") {
		t.Fatalf("resumed context lost outline/summary/references: %q", sectionTwoRequest)
	}
	if strings.Contains(allContext.String(), bodies[1]) {
		t.Fatal("resumed context carried a previous section's body")
	}

	// Release the abandoned stream so the old goroutine can exit cleanly.
	close(first.proceed)
	select {
	case <-first.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("interrupted provider stream did not exit")
	}
}

// A provider-advertised context window is an upper bound on a report budget,
// even when the caller asks for more.
type windowProvider struct {
	answerProvider
	window int64
}

func (p windowProvider) ListModels(context.Context) ([]model.ModelInfo, error) {
	window := p.window
	return []model.ModelInfo{{
		ID: "gpt-test", Capabilities: model.ModelCapabilities{ContextWindow: &window},
	}}, nil
}

func TestSeam1GenerationBudgetClampsToProviderLimit(t *testing.T) {
	svc, _ := stateTestService(t, filepath.Join(t.TempDir(), "sasmita.db"), windowProvider{window: 4096})
	startHandle, err := svc.StartGeneration(context.Background(), domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Small window", Outline: reportOutline(),
		BudgetTokens: 1_000_000, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatal(err)
	}
	if startHandle.Task.BudgetTokens <= 0 || startHandle.Task.BudgetTokens > 4096 {
		t.Fatalf("budget = %d, want clamped to the 4096-token window", startHandle.Task.BudgetTokens)
	}
}
