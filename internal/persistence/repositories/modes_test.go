package repositories_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func TestUserModesRoundTripWithDeterministicToolIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sasmita.db")
	store := newStore(t, path)
	ctx := t.Context()
	now := time.Now().UTC()

	mode := &domain.UserMode{
		ID: "mode-review", Name: "Review", Instructions: "Review the draft.",
		// Deliberately unsorted and duplicated: the stored JSON must be
		// deterministic so approval snapshots and syncs do not churn.
		ToolIDs:           []string{"mcp_git_status", "calculator", "read_document", "calculator"},
		SkillIDs:          []string{},
		Workspace:         "attached",
		PermissionProfile: "read-only",
		ContextPolicy:     "full-history",
		CreatedAt:         now, UpdatedAt: now,
	}
	if err := store.CreateUserMode(ctx, mode); err != nil {
		t.Fatal(err)
	}

	got, err := store.GetUserMode(ctx, "mode-review")
	if err != nil {
		t.Fatal(err)
	}
	wantIDs := []string{"calculator", "mcp_git_status", "read_document"}
	if !equalStrings(got.ToolIDs, wantIDs) {
		t.Fatalf("tool IDs = %v, want %v", got.ToolIDs, wantIDs)
	}
	if got.Workspace != "attached" || got.PermissionProfile != "read-only" {
		t.Fatalf("scope/profile were not persisted: %+v", got)
	}

	// Read the raw column: deterministic JSON is part of the on-disk contract.
	db, err := sqlite.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var raw string
	if err := db.QueryRow(`SELECT tool_ids_json FROM user_modes WHERE id = ?`, "mode-review").Scan(&raw); err != nil {
		t.Fatal(err)
	}
	if raw != `["calculator","mcp_git_status","read_document"]` {
		t.Fatalf("tool_ids_json = %s", raw)
	}

	all, err := store.ListUserModes(ctx)
	if err != nil || len(all) != 1 || all[0].ID != "mode-review" {
		t.Fatalf("ListUserModes = %v, %v", all, err)
	}

	mode.Name = "Final review"
	mode.ToolIDs = []string{"calculator"}
	mode.Workspace = "project"
	mode.UpdatedAt = now.Add(time.Minute)
	if err := store.UpdateUserMode(ctx, mode); err != nil {
		t.Fatal(err)
	}
	updated, err := store.GetUserMode(ctx, "mode-review")
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Final review" || updated.Workspace != "project" || !equalStrings(updated.ToolIDs, []string{"calculator"}) {
		t.Fatalf("update was not persisted: %+v", updated)
	}

	if err := store.DeleteUserMode(ctx, "mode-review"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.GetUserMode(ctx, "mode-review"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("Get after Delete error = %v", err)
	}
	if err := store.DeleteUserMode(ctx, "mode-review"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("second Delete error = %v", err)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
