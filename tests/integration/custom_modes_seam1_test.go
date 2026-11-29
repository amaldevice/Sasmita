package integration_test

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	modescatalog "github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

// Seam 1: a user Mode is persisted, appears beside the read-only built-ins in
// the Mode chip, and keeps the same re-read preflight as a built-in switch.
func TestSeam1UserModeLifecycleAndSwitchPreflight(t *testing.T) {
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
	now := time.Now()
	if err := store.CreateProject(ctx, &domain.Project{ID: "p1", Name: "Work", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	svc := appsvc.New(store, appsvc.Config{DefaultModel: "gpt-test", NewID: newIDGenerator()})
	conv, err := svc.CreateConversation(ctx, "p1", "Custom Modes", "chat")
	if err != nil {
		t.Fatal(err)
	}

	created, err := svc.CreateUserMode(ctx, appsvc.UserModeInput{
		Name: "Review", Instructions: "Review the draft.",
		ToolIDs:           []string{"mcp_git_status", "calculator"},
		Workspace:         "attached",
		PermissionProfile: "read-only",
		ContextPolicy:     "full-history",
	})
	if err != nil {
		t.Fatal(err)
	}
	if created.ID == "" || created.BuiltIn || !created.Available {
		t.Fatalf("created Mode is not a selectable user Mode: %+v", created)
	}

	listed := svc.ListModes(ctx)
	if len(listed) != len(modescatalog.List())+1 {
		t.Fatalf("ListModes returned %d Modes, want built-ins plus the user Mode", len(listed))
	}
	found := false
	for _, mode := range listed {
		if mode.ID == created.ID {
			found = true
			if mode.Name != "Review" || mode.BuiltIn {
				t.Fatalf("wrong Mode in chip list: %+v", mode)
			}
		}
	}
	if !found {
		t.Fatal("user Mode missing from ListModes")
	}

	// Switching keeps the re-read warning: a long history warns for a user
	// Mode exactly as it does for a built-in.
	if err := store.AddMessage(ctx, &domain.Message{
		ID: "long-turn", ConversationID: conv.ID, Role: domain.RoleUser,
		Content: domain.TextContent(strings.Repeat("a", 20000)), CreatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	estimate, err := svc.EstimateSwitch(ctx, conv.ID, "gpt-test", created.ID)
	if err != nil {
		t.Fatalf("a user Mode must be accepted by EstimateSwitch: %v", err)
	}
	if !estimate.Warn || !estimate.Estimated {
		t.Fatalf("re-read warning was lost for a user Mode: %+v", estimate)
	}

	copyMode, err := svc.DuplicateUserMode(ctx, created.ID)
	if err != nil || copyMode.ID == created.ID || copyMode.Name == created.Name {
		t.Fatalf("duplicate = %+v, %v", copyMode, err)
	}
	updated, err := svc.UpdateUserMode(ctx, created.ID, appsvc.UserModeInput{
		Name: "Final review", ToolIDs: []string{"read_document"},
		Workspace: "project", PermissionProfile: "read-only", ContextPolicy: "full-history",
	})
	if err != nil || updated.Name != "Final review" || updated.Workspace != "project" {
		t.Fatalf("update = %+v, %v", updated, err)
	}
	if err := svc.DeleteUserMode(ctx, created.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteUserMode(ctx, created.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("deleting twice error = %v", err)
	}

	if _, err := svc.CreateUserMode(ctx, appsvc.UserModeInput{Name: "chat"}); err == nil {
		t.Fatal("a user Mode may not shadow a built-in name or ID")
	}
}
