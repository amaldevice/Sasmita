package desktop_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
)

// A restore closes the live database handle; refusing it while any run is
// still active (including a paused run, which can be resumed) keeps that run
// from being stranded on a closed handle. Once the run settles, the same
// restore proceeds.
func TestRestoreDataRefusedWhileRunActive(t *testing.T) {
	ctx := context.Background()
	paths := backup.Paths{
		DB:        filepath.Join(t.TempDir(), "sasmita.db"),
		Artifacts: filepath.Join(t.TempDir(), "artifacts"),
		Media:     filepath.Join(t.TempDir(), "media"),
	}
	backupSvc := backup.NewService(paths)
	db, err := backupSvc.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer backupSvc.Close()
	store := repositories.New(db)
	bindings := desktop.NewService(appsvc.New(store, appsvc.Config{Provider: stubProvider{}}))
	bindings.SetBackup(backupSvc)

	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work"}); err != nil {
		t.Fatal(err)
	}
	conv, err := bindings.CreateConversation(ctx, "p1", "Restore guard", "chat")
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "backup.tar.gz")
	if _, err := backupSvc.Snapshot(db, archive); err != nil {
		t.Fatal(err)
	}
	if err := store.CreateRun(ctx, &domain.Run{
		ID:             "r1",
		ConversationID: conv.ID,
		Status:         domain.RunRunning,
		StartedAt:      time.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := bindings.RestoreData(ctx, archive); !errors.Is(err, backup.ErrRestoreWhileRunActive) {
		t.Fatalf("restore during active run = %v, want ErrRestoreWhileRunActive", err)
	}
	if backupSvc.DB() != db {
		t.Fatal("refused restore disturbed the live handle")
	}

	// A paused run still has an active row and can be resumed, so it must
	// also block the restore (a swap would strand it on a closed handle).
	if err := store.UpdateRunStatus(ctx, "r1", domain.RunPaused, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := bindings.RestoreData(ctx, archive); !errors.Is(err, backup.ErrRestoreWhileRunActive) {
		t.Fatalf("restore with a paused run = %v, want ErrRestoreWhileRunActive", err)
	}
	if backupSvc.DB() != db {
		t.Fatal("refused restore disturbed the live handle")
	}

	// Once the run reaches a terminal state, the restore proceeds.
	if err := store.UpdateRunStatus(ctx, "r1", domain.RunCancelling, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateRunStatus(ctx, "r1", domain.RunCancelled, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := bindings.RestoreData(ctx, archive); err != nil {
		t.Fatalf("restore after run settled: %v", err)
	}
}
