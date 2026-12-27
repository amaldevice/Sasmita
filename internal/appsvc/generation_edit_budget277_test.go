package appsvc_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam (#277): a budget addition that lands while an edit is being persisted
// survives. The clock is the gate: every time the edit asks for the time, one
// ExtendBudget call completes before the edit continues, so an addition lands
// at each such point of the save, without sleeping.
func TestExtendBudgetDuringEditPersistIsNotLost277(t *testing.T) {
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	ctx := context.Background()
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)

	var svc *appsvc.Service
	var added int64
	editing := false
	svc = appsvc.New(store, appsvc.Config{
		Artifacts: &artifacts.Service{Store: artifacts.NewStore(t.TempDir())},
		Now: func() time.Time {
			if editing {
				editing = false // ExtendBudget reads the clock too
				if _, err := svc.ExtendBudget(ctx, "t-persist", 500); err != nil {
					t.Errorf("ExtendBudget during edit: %v", err)
				} else {
					added += 500
				}
				editing = true
			}
			return now
		},
	})
	seedBudgetTask(t, store, "t-persist", domain.GenerationPaused, 10_000)

	editing = true
	_, err = svc.RewriteSelection(ctx, "t-persist", "t-persist-s1", "pertama", "utama", 0)
	editing = false
	if err != nil {
		t.Fatalf("RewriteSelection: %v", err)
	}
	if added == 0 {
		t.Fatal("no budget addition landed during the edit")
	}
	final, err := svc.GetGenerationTask(ctx, "t-persist")
	if err != nil {
		t.Fatal(err)
	}
	if final.BudgetTokens != 10_000+added {
		t.Fatalf("stored budget = %d, want %d (every successful addition kept)", final.BudgetTokens, 10_000+added)
	}
	if final.Sections[0].Content != "paragraf utama." {
		t.Fatalf("section content = %q, want the edit kept", final.Sections[0].Content)
	}
}
