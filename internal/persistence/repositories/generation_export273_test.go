package repositories_test

import (
	"context"
	"sync"
	"testing"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// Seam (#273): a section commit adds its token delta and artifact ID to the
// stored task row instead of replacing them with the caller's snapshot, so a
// marker installed after that snapshot was taken survives.
func TestCommitFinishedSectionAddsToStoredProgress273(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	task := &domain.GenerationTask{
		ID: "task-add", Title: "Additive",
		Status: domain.GenerationDrafting, OutlineApproved: true,
		BudgetTokens: 10_000, UsedTokens: 7, CurrentRunID: "run-1",
		ArtifactIDs: []string{"sec-art-0"},
		Outline:     []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections: []domain.ReportSection{{
			ID: "task-add-s1", TaskID: "task-add", OutlineID: "o1", Position: 1, Title: "A",
			State: domain.SectionDrafting, CreatedAt: now, UpdatedAt: now,
		}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
	// An export lands while the section is drafting.
	winner, installed, err := store.InstallExportMarkerIfAbsent(ctx, "task-add", "export:winner-art", now)
	if err != nil || !installed || winner != "export:winner-art" {
		t.Fatalf("InstallExportMarkerIfAbsent = %q,%v,%v", winner, installed, err)
	}
	// A second installer loses and learns the winner.
	winner2, installed2, err := store.InstallExportMarkerIfAbsent(ctx, "task-add", "export:loser-art", now)
	if err != nil || installed2 || winner2 != "export:winner-art" {
		t.Fatalf("second InstallExportMarkerIfAbsent = %q,%v,%v, want winner kept", winner2, installed2, err)
	}

	section := task.Sections[0]
	section.State = domain.SectionDone
	section.Content = "body"
	section.ArtifactID = "sec-art-1"
	progress := repositories.GenerationProgress{
		UsedDelta: 42, ArtifactIDs: []string{"sec-art-1"}, ContinuitySummary: "ok",
	}
	if err := store.CommitFinishedSection(ctx, "task-add", "run-1", &section, progress, now); err != nil {
		t.Fatalf("CommitFinishedSection: %v", err)
	}
	got, err := store.GetGenerationTask(ctx, "task-add")
	if err != nil {
		t.Fatal(err)
	}
	if got.UsedTokens != 49 {
		t.Fatalf("UsedTokens = %d, want 49 (stored 7 + delta 42)", got.UsedTokens)
	}
	want := []string{"sec-art-0", "export:winner-art", "sec-art-1"}
	if len(got.ArtifactIDs) != len(want) {
		t.Fatalf("ArtifactIDs = %v, want %v", got.ArtifactIDs, want)
	}
	for i := range want {
		if got.ArtifactIDs[i] != want[i] {
			t.Fatalf("ArtifactIDs = %v, want %v", got.ArtifactIDs, want)
		}
	}
}

// Seam (#273): concurrent installers produce exactly one marker.
func TestInstallExportMarkerConcurrent273(t *testing.T) {
	ctx := context.Background()
	store, now := newGenerationStateMachineStore(t)
	task := &domain.GenerationTask{
		ID: "task-conc", Title: "Concurrent",
		Status: domain.GenerationDrafting, OutlineApproved: true, BudgetTokens: 1000,
		Outline:   []domain.OutlineItem{{ID: "o1", Title: "A"}},
		Sections:  []domain.ReportSection{{ID: "task-conc-s1", TaskID: "task-conc", OutlineID: "o1", Position: 1, Title: "A", State: domain.SectionQueued, CreatedAt: now, UpdatedAt: now}},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		t.Fatal(err)
	}
	const n = 8
	start := make(chan struct{})
	var wg sync.WaitGroup
	winners := make([]string, n)
	installed := make([]bool, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			w, ins, err := store.InstallExportMarkerIfAbsent(ctx, "task-conc", "export:art-"+string(rune('0'+i)), now)
			winners[i], installed[i], errs[i] = w, ins, err
		}(i)
	}
	close(start)
	wg.Wait()
	winCount := 0
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			t.Fatalf("installer %d: %v", i, errs[i])
		}
		if winners[i] != winners[0] {
			t.Fatalf("installer %d winner %q != %q", i, winners[i], winners[0])
		}
		if installed[i] {
			winCount++
		}
	}
	if winCount != 1 {
		t.Fatalf("installed count = %d, want exactly 1", winCount)
	}
	got, err := store.GetGenerationTask(ctx, "task-conc")
	if err != nil {
		t.Fatal(err)
	}
	markers := 0
	for _, id := range got.ArtifactIDs {
		if id == winners[0] {
			markers++
		}
	}
	if markers != 1 {
		t.Fatalf("stored winner markers = %d, want 1: %v", markers, got.ArtifactIDs)
	}
}
