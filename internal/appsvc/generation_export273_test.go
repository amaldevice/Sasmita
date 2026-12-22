package appsvc_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// exportGateProvider answers the first section immediately (usage 10+5) and
// holds the second section open until released, reporting the same usage.
type exportGateProvider struct {
	mu            sync.Mutex
	calls         int
	secondStarted chan struct{}
	release       chan struct{}
	once          sync.Once
}

func (p *exportGateProvider) Name() string { return "export-gate-report" }

func (p *exportGateProvider) Stream(ctx context.Context, _ model.StreamRequest, emit func(model.StreamEvent)) error {
	p.mu.Lock()
	p.calls++
	n := p.calls
	p.mu.Unlock()
	if n > 1 {
		p.once.Do(func() { close(p.secondStarted) })
		<-p.release
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	emit(model.StreamEvent{Kind: model.EventTextDelta, Text: fmt.Sprintf("section %d body", n)})
	emit(model.StreamEvent{Kind: model.EventUsage, Usage: &model.Usage{InputTokens: 10, OutputTokens: 5}})
	return nil
}

// Seam (#273, bug 8): section 1 finished, section 2 held at the provider,
// export, release section 2, export again. Both exports must be versions of
// the same artifact, every section artifact must survive in the task list,
// and UsedTokens must equal the sum over both sections (15 + 15).
func TestExportDuringDraftingVersionsSameArtifact273(t *testing.T) {
	p := &exportGateProvider{secondStarted: make(chan struct{}), release: make(chan struct{})}
	_, svc := newReportTestServiceWithArtifacts(t, p)
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Export mid-draft",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}, {ID: "o2", Title: "B"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if _, err := svc.ApproveOutline(ctx, handle.Task.ID); err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	taskID := handle.Task.ID
	select {
	case <-p.secondStarted:
	case <-time.After(10 * time.Second):
		t.Fatal("second section never reached the provider")
	}

	first, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("ExportReport during drafting: %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("first export version = %d, want 1", first.Version)
	}

	close(p.release)
	done := waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)

	second, err := svc.ExportReport(ctx, taskID)
	if err != nil {
		t.Fatalf("ExportReport after drafting: %v", err)
	}
	if second.ArtifactID != first.ArtifactID {
		t.Fatalf("second export forked to artifact %q, want version of %q", second.ArtifactID, first.ArtifactID)
	}
	if second.Version != first.Version+1 {
		t.Fatalf("second export version = %d, want %d", second.Version, first.Version+1)
	}

	final, err := svc.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	_ = done
	if final.UsedTokens != 30 {
		t.Fatalf("UsedTokens = %d, want 30 (15 per section)", final.UsedTokens)
	}
	markers := 0
	for _, id := range final.ArtifactIDs {
		if strings.HasPrefix(id, "export:") {
			markers++
			if id != "export:"+first.ArtifactID {
				t.Fatalf("export marker = %q, want export:%q", id, first.ArtifactID)
			}
		}
	}
	if markers != 1 {
		t.Fatalf("export markers = %d, want exactly 1: %v", markers, final.ArtifactIDs)
	}
	for i, section := range final.Sections {
		if section.ArtifactID == "" {
			t.Fatalf("section %d lost its artifact: %+v", i, section)
		}
		found := false
		for _, id := range final.ArtifactIDs {
			if id == section.ArtifactID {
				found = true
			}
		}
		if !found {
			t.Fatalf("section %d artifact %q missing from task list %v", i, section.ArtifactID, final.ArtifactIDs)
		}
	}
	if len(final.Sections) != 2 {
		t.Fatalf("sections = %d, want 2", len(final.Sections))
	}
}

// Seam (#273): the first two exports run concurrently. Exactly one export
// artifact is linked to the task and both callers receive that same ID
// (versions 1 and 2 in some order).
func TestConcurrentFirstExportsShareOneArtifact273(t *testing.T) {
	_, svc := newReportTestServiceWithArtifacts(t, scriptReportProvider{
		text:  "body text",
		usage: &model.Usage{InputTokens: 3, OutputTokens: 2},
	})
	ctx := context.Background()
	handle, err := svc.StartGeneration(ctx, domain.StartGenerationRequest{
		Title:   "Concurrent exports",
		Outline: []domain.OutlineItem{{ID: "o1", Title: "A"}},
	})
	if err != nil {
		t.Fatalf("StartGeneration: %v", err)
	}
	if _, err := svc.ApproveOutline(ctx, handle.Task.ID); err != nil {
		t.Fatalf("ApproveOutline: %v", err)
	}
	taskID := handle.Task.ID
	waitForTaskStatus(t, svc, taskID, domain.GenerationCompleted)

	var _ *appsvc.Service = svc
	start := make(chan struct{})
	type result struct {
		exp *appsvc.ReportExport
		err error
	}
	results := make(chan result, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			exp, err := svc.ExportReport(ctx, taskID)
			results <- result{exp, err}
		}()
	}
	close(start)
	var got []*appsvc.ReportExport
	for i := 0; i < 2; i++ {
		r := <-results
		if r.err != nil {
			t.Fatalf("concurrent ExportReport: %v", r.err)
		}
		got = append(got, r.exp)
	}
	if got[0].ArtifactID != got[1].ArtifactID {
		t.Fatalf("concurrent first exports forked: %q vs %q", got[0].ArtifactID, got[1].ArtifactID)
	}
	versions := map[int]bool{got[0].Version: true, got[1].Version: true}
	if len(versions) != 2 || !versions[1] || !versions[2] {
		t.Fatalf("concurrent export versions = %d, %d; want 1 and 2", got[0].Version, got[1].Version)
	}
	final, err := svc.GetGenerationTask(ctx, taskID)
	if err != nil {
		t.Fatal(err)
	}
	markers := 0
	for _, id := range final.ArtifactIDs {
		if id == "export:"+got[0].ArtifactID {
			markers++
		}
	}
	if markers != 1 {
		t.Fatalf("linked export markers = %d, want exactly 1: %v", markers, final.ArtifactIDs)
	}
}
