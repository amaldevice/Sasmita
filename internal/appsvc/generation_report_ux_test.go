package appsvc_test

// T3 (issue #175, R-13): report UX leftovers on the backend seam.
//   - ContinueSection joins the existing body and the model continuation with
//     a blank line so two paragraphs never fuse into one run-on line.
//   - ExportReport renders section markdown as real blocks (one <p> per
//     paragraph) instead of a single escaped <p> wrapping the whole body.

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// newReportUXTestService mirrors newReportTestServiceWithArtifacts but keeps
// the artifact service handle so the test can read the exported source back.
func newReportUXTestService(t *testing.T, provider model.ModelProvider) (*repositories.Store, *appsvc.Service, *artifacts.Service) {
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
	artSvc := &artifacts.Service{Store: artifacts.NewStore(t.TempDir())}
	svc := appsvc.New(store, appsvc.Config{
		Provider:  provider,
		Artifacts: artSvc,
		Now:       func() time.Time { return now },
		NewID:     func() string { n++; return "id-ux-" + string(rune('0'+n)) },
	})
	return store, svc, artSvc
}

func seedPausedReportTask(t *testing.T, store *repositories.Store, content string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	task := &domain.GenerationTask{
		ID: "t-continue", Title: "Laporan",
		Status: domain.GenerationPaused, OutlineApproved: true, BudgetTokens: 10000,
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections: []domain.ReportSection{{
			ID: "s-cont", TaskID: "t-continue", OutlineID: "o1", Position: 1, Title: "A",
			State: domain.SectionDone, Content: content, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
}

func TestContinueSectionJoinsWithBlankLine(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "paragraf kedua."})
	seedPausedReportTask(t, store, "paragraf pertama.")
	section, err := svc.ContinueSection(context.Background(), "t-continue", "s-cont", "tambah detail", 0)
	if err != nil {
		t.Fatalf("ContinueSection: %v", err)
	}
	want := "paragraf pertama.\n\nparagraf kedua."
	if section.Content != want {
		t.Fatalf("continued content = %q, want %q", section.Content, want)
	}
}

func TestExportReportRendersParagraphBlocks(t *testing.T) {
	store, svc, artSvc := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedPausedReportTask(t, store, "paragraf satu.\n\nparagraf dua.")
	exported, err := svc.ExportReport(context.Background(), "t-continue")
	if err != nil {
		t.Fatalf("ExportReport: %v", err)
	}
	opened, err := artSvc.Open(context.Background(), exported.ArtifactID)
	if err != nil {
		t.Fatalf("Open export artifact: %v", err)
	}
	latest, err := opened.Latest()
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	if count := strings.Count(latest.Source, "<p>"); count < 2 {
		t.Fatalf("export source has %d <p> blocks, want at least 2:\n%s", count, latest.Source)
	}
	if strings.Contains(latest.Source, "paragraf satu.\n\nparagraf dua.") {
		t.Fatalf("export wraps the whole body in one block:\n%s", latest.Source)
	}
}

func TestExtendBudgetGrowsPausedTask(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedPausedReportTask(t, store, "paragraf pertama.")
	grown, err := svc.ExtendBudget(context.Background(), "t-continue", 5000)
	if err != nil {
		t.Fatalf("ExtendBudget: %v", err)
	}
	if grown.BudgetTokens != 15000 {
		t.Fatalf("budget = %d, want 15000", grown.BudgetTokens)
	}
	if _, err := svc.ExtendBudget(context.Background(), "t-continue", 0); err == nil {
		t.Fatal("ExtendBudget(0) succeeded, want invalid argument")
	}
}

// seedEditRunTask mirrors seedPausedReportTask but attaches the task to a
// finished run row, so edit usage has a usage_records parent to attach to
// (spec #175 pt.2, R-10). Runs own no conversation here: the report is
// standalone and run_id is what the usage row hangs off.
func seedEditRunTask(t *testing.T, store *repositories.Store, content string) {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	if err := store.StartRetryTx(ctx, &domain.Run{
		ID: "r-edit-1", Status: domain.RunCompleted,
		ModelRef: "m", ProviderID: "p", StartedAt: now,
	}, now); err != nil {
		t.Fatal(err)
	}
	task := &domain.GenerationTask{
		ID: "t-edit", Title: "Laporan",
		Status: domain.GenerationPaused, OutlineApproved: true, BudgetTokens: 10000,
		CurrentRunID: "r-edit-1",
		Outline:      []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections: []domain.ReportSection{{
			ID: "s-edit", TaskID: "t-edit", OutlineID: "o1", Position: 1, Title: "A",
			State: domain.SectionDone, Content: content, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
}

func TestRegenerateSectionRecordsEditUsage(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{
		text:  "versi baru.",
		usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 10, OutputTokens: 20},
	})
	seedEditRunTask(t, store, "versi lama.")
	if _, err := svc.RegenerateSection(context.Background(), "t-edit", "s-edit", 0); err != nil {
		t.Fatalf("RegenerateSection: %v", err)
	}
	rows, err := store.ListUsage(context.Background(), "r-edit-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].InputTokens != 10 || rows[0].OutputTokens != 20 {
		t.Fatalf("edit usage rows = %+v, want one row with 10 in / 20 out", rows)
	}
	task, err := store.GetGenerationTask(context.Background(), "t-edit")
	if err != nil {
		t.Fatal(err)
	}
	if task.UsedTokens != 30 {
		t.Fatalf("task UsedTokens = %d, want 30", task.UsedTokens)
	}
}

func TestContinueSectionSkipsUsageWithoutRun(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{
		text:  "lanjutan.",
		usage: &model.Usage{ProviderID: "p", ModelID: "m", InputTokens: 5, OutputTokens: 5},
	})
	// seedPausedReportTask attaches no run: usage must still fold into the
	// task budget without failing on the missing usage_records parent.
	seedPausedReportTask(t, store, "awal.")
	if _, err := svc.ContinueSection(context.Background(), "t-continue", "s-cont", "", 0); err != nil {
		t.Fatalf("ContinueSection: %v", err)
	}
	rows, err := store.ListUsage(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("usage rows without run = %+v, want none", rows)
	}
	task, err := store.GetGenerationTask(context.Background(), "t-continue")
	if err != nil {
		t.Fatal(err)
	}
	if task.UsedTokens != 10 {
		t.Fatalf("task UsedTokens = %d, want 10", task.UsedTokens)
	}
}

func TestExportReportRendersMarkdownBlocks(t *testing.T) {
	store, svc, artSvc := newReportUXTestService(t, scriptReportProvider{text: "x"})
	seedPausedReportTask(t, store, "# Ringkasan\n\n- poin satu\n- poin dua\n\n1. langkah satu\n\n```go\nfmt.Println(\"<x>\")\n```\n\n**tebal** dan *miring* serta `kode` dan [tautan](https://example.com) dan [jahat](javascript:alert(1)) serta <script>alert(1)</script>")
	exported, err := svc.ExportReport(context.Background(), "t-continue")
	if err != nil {
		t.Fatalf("ExportReport: %v", err)
	}
	opened, err := artSvc.Open(context.Background(), exported.ArtifactID)
	if err != nil {
		t.Fatalf("Open export artifact: %v", err)
	}
	latest, err := opened.Latest()
	if err != nil {
		t.Fatalf("Latest: %v", err)
	}
	for _, want := range []string{
		"<h1>Ringkasan</h1>", "<ul>", "<li>poin satu</li>", "<ol>", "<li>langkah satu</li>",
		"<pre><code>", "<strong>tebal</strong>", "<em>miring</em>", "<code>kode</code>",
		`<a href="https://example.com">tautan</a>`, "&lt;script&gt;",
	} {
		if !strings.Contains(latest.Source, want) {
			t.Fatalf("export source misses %q:\n%s", want, latest.Source)
		}
	}
	if strings.Contains(latest.Source, "javascript:") {
		t.Fatalf("export renders a non-http link:\n%s", latest.Source)
	}
}

func TestListArtifactsHidesSectionVersions(t *testing.T) {
	store, svc, _ := newReportUXTestService(t, scriptReportProvider{text: "versi baru."})
	seedEditRunTask(t, store, "versi lama.")
	if _, err := svc.RegenerateSection(context.Background(), "t-edit", "s-edit", 0); err != nil {
		t.Fatalf("RegenerateSection: %v", err)
	}
	task, err := store.GetGenerationTask(context.Background(), "t-edit")
	if err != nil {
		t.Fatal(err)
	}
	sectionArtifact := ""
	for _, section := range task.Sections {
		sectionArtifact = section.ArtifactID
	}
	if sectionArtifact == "" {
		t.Fatal("regenerated section owns no artifact")
	}
	exported, err := svc.ExportReport(context.Background(), "t-edit")
	if err != nil {
		t.Fatalf("ExportReport: %v", err)
	}
	items, err := svc.ListArtifacts(context.Background())
	if err != nil {
		t.Fatalf("ListArtifacts: %v", err)
	}
	seen := map[string]bool{}
	for _, item := range items {
		seen[item.ID] = true
	}
	if seen[sectionArtifact] {
		t.Fatalf("section version artifact %q is listed in the library", sectionArtifact)
	}
	if !seen[exported.ArtifactID] {
		t.Fatalf("export artifact %q is hidden from the library", exported.ArtifactID)
	}
}
