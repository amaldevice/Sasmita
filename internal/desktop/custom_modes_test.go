package desktop_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// The IPC DTO must mark built-ins read-only and carry a created user Mode so
// the Settings editor can distinguish the two.
func TestBindingsExposeUserModeCommands(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	nextID := 0
	bindings := desktop.NewService(appsvc.New(store, appsvc.Config{
		Provider: stubProvider{}, NewID: func() string {
			nextID++
			return fmt.Sprintf("mode-%d", nextID)
		},
		Now: func() time.Time { return time.Now() },
	}))

	builtins := bindings.ListModes(ctx)
	for _, mode := range builtins {
		if !mode.BuiltIn {
			t.Fatalf("built-in DTO is editable: %+v", mode)
		}
	}

	created, err := bindings.CreateUserMode(ctx, desktop.ModeInputDTO{
		Name: "Review", Instructions: "Review the draft.",
		ToolIDs:           []string{"calculator", "mcp_git_status"},
		Workspace:         "attached",
		PermissionProfile: "read-only",
		ContextPolicy:     "full-history",
	})
	if err != nil || created.ID != "mode-1" || created.BuiltIn {
		t.Fatalf("CreateUserMode = %+v, %v", created, err)
	}

	all := bindings.ListModes(ctx)
	if len(all) != len(builtins)+1 {
		t.Fatalf("ListModes returned %d DTOs, want built-ins plus one user Mode", len(all))
	}
	duplicate, err := bindings.DuplicateUserMode(ctx, created.ID)
	if err != nil || duplicate.ID == created.ID || duplicate.BuiltIn {
		t.Fatalf("DuplicateUserMode = %+v, %v", duplicate, err)
	}
	updated, err := bindings.UpdateUserMode(ctx, created.ID, desktop.ModeInputDTO{
		Name: "Final review", ToolIDs: []string{"read_document"},
		Workspace: "project", PermissionProfile: "read-only", ContextPolicy: "full-history",
	})
	if err != nil || updated.Name != "Final review" {
		t.Fatalf("UpdateUserMode = %+v, %v", updated, err)
	}
	if err := bindings.DeleteUserMode(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
}
