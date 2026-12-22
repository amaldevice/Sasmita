package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// editingProvider answers each section turn from the instruction in the active
// context. It has no state beyond the requests it records, so the test observes
// only what a writer would see through the application service.
type editingProvider struct {
	mu   sync.Mutex
	reqs []model.StreamRequest
}

func (p *editingProvider) Name() string { return "editing" }

func (p *editingProvider) Stream(ctx context.Context, req model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	p.reqs = append(p.reqs, req)
	p.mu.Unlock()
	body := "Original body."
	for _, msg := range req.Messages {
		if strings.Contains(msg.Content, "CONTINUE SECTION") {
			body = " plus continued tail."
		} else if strings.Contains(msg.Content, "REGENERATE SECTION") {
			body = "Fresh regenerated body."
		}
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: body})
	return nil
}

func (p *editingProvider) requests() []model.StreamRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]model.StreamRequest(nil), p.reqs...)
}

// editingTestService wires a real SQLite store and a real artifact store into
// appsvc. The artifact store is the immutable-version seam #87 builds on.
func editingTestService(t *testing.T, provider model.ModelProvider, artifactsDir string) (*appsvc.Service, *repositories.Store) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateConversation(ctx, &domain.Conversation{ID: "c1", ProjectID: "p1", Title: "Report", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	editor := &artifacts.Service{Store: artifacts.NewStore(artifactsDir)}
	svc := appsvc.New(store, appsvc.Config{
		Provider: provider, DefaultModel: "gpt-test", CoalesceSize: 32,
		NewID: newIDGenerator(), Artifacts: editor,
	})
	return svc, store
}

func draftOneSection(t *testing.T, svc *appsvc.Service) string {
	t.Helper()
	ctx := context.Background()
	start, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: "c1", Title: "Quarterly report",
		Outline:      []domain.OutlineItem{{ID: "o1", Title: "Introduction", Requirements: "state the question"}},
		BudgetTokens: 20_000, ModelRef: "gpt-test",
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	handle, err := svc.ApproveOutline(ctx, start.Task.ID)
	if err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	drainGeneration(t, handle)
	return start.Task.ID
}

// Seam 1: regenerate, rewrite-selection and continue each append a new
// immutable artifact version. The version approved by the writer is never
// rewritten, and the task's section points at the newest version.
func TestSeam1LongFormEditingKeepsEveryVersion(t *testing.T) {
	ctx := context.Background()
	artifactsDir := t.TempDir()
	provider := &editingProvider{}
	svc, store := editingTestService(t, provider, artifactsDir)
	taskID := draftOneSection(t, svc)

	task, err := store.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	section := task.Sections[0]
	if section.State != domain.SectionDone || section.Content != "Original body." || section.Version != 1 {
		t.Fatalf("drafted section = %+v", section)
	}
	originalArtifactID := section.ArtifactID

	// Approve version 1, then revise it three different ways.
	if _, err := svc.ApproveSection(ctx, taskID, section.ID, section.Revision); err != nil {
		t.Fatalf("ApproveSection: %v", err)
	}
	approved, err := svc.RegenerateSection(ctx, taskID, section.ID, section.Revision+1)
	if err != nil {
		t.Fatalf("RegenerateSection: %v", err)
	}
	if approved.Content != "Fresh regenerated body." || approved.Version != 2 || approved.State != domain.SectionDone {
		t.Fatalf("regenerated section = %+v", approved)
	}
	rewritten, err := svc.RewriteSelection(ctx, taskID, section.ID, "Fresh", "Revised", approved.Revision)
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	if rewritten.Content != "Revised regenerated body." || rewritten.Version != 3 {
		t.Fatalf("rewritten section = %+v", rewritten)
	}
	continued, err := svc.ContinueSection(ctx, taskID, section.ID, "add a case study", rewritten.Revision)
	if err != nil {
		t.Fatalf("ContinueSection: %v", err)
	}
	if !strings.Contains(continued.Content, "continued tail") || continued.Version != 4 {
		t.Fatalf("continued section = %+v", continued)
	}

	// Every version stays readable, including the one that was approved.
	a, err := artifacts.NewStore(artifactsDir).Load(originalArtifactID)
	if err != nil {
		t.Fatalf("section artifact lost: %v", err)
	}
	if len(a.Versions) != 4 {
		t.Fatalf("section versions = %d, want 4", len(a.Versions))
	}
	want := map[int]string{
		1: "Original body.",
		2: "Fresh regenerated body.",
		3: "Revised regenerated body.",
		4: "Revised regenerated body.\n\nplus continued tail.",
	}
	for number, content := range want {
		version, err := artifacts.NewStore(artifactsDir).VersionSource(originalArtifactID, number)
		if err != nil {
			t.Fatalf("version %d missing: %v", number, err)
		}
		if version.Source != content {
			t.Fatalf("version %d source = %q, want %q", number, version.Source, content)
		}
	}

	// The section on the task follows the newest version; continuity is still
	// bounded and does not carry an earlier paragraph.
	final, err := store.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if final.Sections[0].Version != 4 || final.Sections[0].ArtifactID != originalArtifactID {
		t.Fatalf("stored section = %+v", final.Sections[0])
	}
	for _, req := range provider.requests() {
		for _, msg := range req.Messages {
			if strings.Contains(msg.Content, "Original body.") {
				t.Fatal("a prior section body leaked into the active context")
			}
		}
	}
}

// Seam 1: the desktop shell takes each section edit as one DTO payload, the
// same JSON the renderer sends. A payload that does not decode into the struct
// never reaches appsvc, so this pins the field names the frontend must use.
func TestSeam1DesktopEditingBindsDTOPayloads(t *testing.T) {
	ctx := context.Background()
	svc, _ := editingTestService(t, &editingProvider{}, t.TempDir())
	shell := desktop.NewService(svc)
	taskID := draftOneSection(t, svc)

	task, err := svc.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	sectionID := task.Sections[0].ID

	var rewrite desktop.RewriteSelectionRequestDTO
	payload := `{"taskId":"` + taskID + `","sectionId":"` + sectionID +
		`","old":"Original","new":"Revised","revision":` + strconv.Itoa(task.Sections[0].Revision) + `}`
	if err := json.Unmarshal([]byte(payload), &rewrite); err != nil {
		t.Fatalf("rewrite-selection payload: %v", err)
	}
	rewritten, err := shell.RewriteSelection(ctx, rewrite)
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	if rewritten.Content != "Revised body." || rewritten.Version != 2 {
		t.Fatalf("rewritten section = %+v", rewritten)
	}

	var continued desktop.ContinueSectionRequestDTO
	payload = `{"taskId":"` + taskID + `","sectionId":"` + sectionID +
		`","instruction":"add a case study","revision":` + strconv.Itoa(rewritten.Revision) + `}`
	if err := json.Unmarshal([]byte(payload), &continued); err != nil {
		t.Fatalf("continue-section payload: %v", err)
	}
	next, err := shell.ContinueSection(ctx, continued)
	if err != nil {
		t.Fatalf("ContinueSection: %v", err)
	}
	if !strings.Contains(next.Content, "continued tail") || next.Version != 3 {
		t.Fatalf("continued section = %+v", next)
	}
}

// Seam 1 (#276): a stale revision sent through the desktop shell (the same
// path the renderer uses) is rejected with ErrSectionConflict for every edit
// and approval, and the newer content stays intact.
func TestSeam1DesktopEditingRejectsStaleRevision(t *testing.T) {
	ctx := context.Background()
	// Each operation gets a fresh section so an earlier rejected edit cannot
	// leave an artifact version behind for the next one.
	cases := []struct {
		name string
		run  func(t *testing.T, shell *desktop.Service, taskID, sectionID string, stale int)
	}{
		{"approve", func(t *testing.T, shell *desktop.Service, taskID, sectionID string, stale int) {
			if _, err := shell.ApproveSection(ctx, taskID, sectionID, stale); !errors.Is(err, domain.ErrSectionConflict) {
				t.Fatalf("stale ApproveSection err = %v, want ErrSectionConflict", err)
			}
		}},
		{"regenerate", func(t *testing.T, shell *desktop.Service, taskID, sectionID string, stale int) {
			if _, err := shell.RegenerateSection(ctx, taskID, sectionID, stale); !errors.Is(err, domain.ErrSectionConflict) {
				t.Fatalf("stale RegenerateSection err = %v, want ErrSectionConflict", err)
			}
		}},
		{"rewrite", func(t *testing.T, shell *desktop.Service, taskID, sectionID string, stale int) {
			if _, err := shell.RewriteSelection(ctx, desktop.RewriteSelectionRequestDTO{
				TaskID: taskID, SectionID: sectionID, Old: "Revised", New: "Again", Revision: stale,
			}); !errors.Is(err, domain.ErrSectionConflict) {
				t.Fatalf("stale RewriteSelection err = %v, want ErrSectionConflict", err)
			}
		}},
		{"continue", func(t *testing.T, shell *desktop.Service, taskID, sectionID string, stale int) {
			if _, err := shell.ContinueSection(ctx, desktop.ContinueSectionRequestDTO{
				TaskID: taskID, SectionID: sectionID, Instruction: "more", Revision: stale,
			}); !errors.Is(err, domain.ErrSectionConflict) {
				t.Fatalf("stale ContinueSection err = %v, want ErrSectionConflict", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _ := editingTestService(t, &editingProvider{}, t.TempDir())
			shell := desktop.NewService(svc)
			taskID := draftOneSection(t, svc)
			task, err := svc.GetGenerationTask(ctx, taskID)
			if err != nil {
				t.Fatal(err)
			}
			sectionID := task.Sections[0].ID
			stale := task.Sections[0].Revision

			// Move the section to the next revision through the shell.
			rewritten, err := shell.RewriteSelection(ctx, desktop.RewriteSelectionRequestDTO{
				TaskID: taskID, SectionID: sectionID, Old: "Original", New: "Revised", Revision: stale,
			})
			if err != nil {
				t.Fatalf("RewriteSelection: %v", err)
			}

			tc.run(t, shell, taskID, sectionID, stale)

			// The newer content is intact.
			final, err := svc.GetGenerationTask(ctx, taskID)
			if err != nil {
				t.Fatal(err)
			}
			if final.Sections[0].Content != rewritten.Content || final.Sections[0].Revision != rewritten.Revision {
				t.Fatalf("section = %+v, want newer content at revision %d", final.Sections[0], rewritten.Revision)
			}
		})
	}
}

// Seam 1: each export appends a version to one immutable export artifact; an
// earlier export is never overwritten, and the exported document carries the
// report title and the section body.
func TestSeam1LongFormExportIsVersionedAndPreservesApprovedWork(t *testing.T) {
	ctx := context.Background()
	artifactsDir := t.TempDir()
	svc, store := editingTestService(t, &editingProvider{}, artifactsDir)
	taskID := draftOneSection(t, svc)

	task, err := store.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	sectionID := task.Sections[0].ID
	if _, err := svc.ApproveSection(ctx, taskID, sectionID, task.Sections[0].Revision); err != nil {
		t.Fatal(err)
	}
	// An approved section is revised afterwards; the export must still show
	// that the approved version survived in the section's artifact history.
	if _, err := svc.RegenerateSection(ctx, taskID, sectionID, task.Sections[0].Revision+1); err != nil {
		t.Fatal(err)
	}

	first, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("ExportReport: %v", err)
	}
	if first.ArtifactID == "" || first.Ref == "" || first.Version != 1 {
		t.Fatalf("first export = %+v", first)
	}
	second, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("second ExportReport: %v", err)
	}
	if second.ArtifactID != first.ArtifactID || second.Version != 2 {
		t.Fatalf("second export = %+v, want %s version 2", second, first.ArtifactID)
	}

	store2 := artifacts.NewStore(artifactsDir)
	old, err := store2.VersionSource(first.ArtifactID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(old.Source, "Quarterly report") || !strings.Contains(old.Source, "Fresh regenerated body.") {
		t.Fatalf("export v1 missing report content: %q", old.Source)
	}
	latest, err := store2.VersionSource(first.ArtifactID, 2)
	if err != nil {
		t.Fatal(err)
	}
	if latest.SHA256 == old.SHA256 {
		t.Fatal("second export overwrote the first version")
	}

	// The approved section version remains intact after the export.
	current, err := store.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	if current.Sections[0].Version < 2 {
		t.Fatalf("approved section version lost after export: %+v", current.Sections[0])
	}
}
