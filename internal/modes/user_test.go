package modes_test

import (
	"context"
	"errors"
	"testing"

	"github.com/amaldevice/sasmita/internal/modes"
)

func userModes() []modes.Mode {
	return []modes.Mode{
		{
			ID: "mode-review", Name: "Review", Instructions: "Review the draft.",
			ToolsetIDs: []string{"read_document", "mcp_git_status"}, SkillIDs: []string{},
			Workspace: "attached", PermissionProfile: "read-only", ContextPolicy: "full-history",
			Available: true, Phase: 0, BuiltIn: false,
		},
	}
}

func TestResolverListsBuiltInsAndUserModes(t *testing.T) {
	resolver := modes.NewResolver(func(context.Context) ([]modes.Mode, error) {
		return userModes(), nil
	})
	all := resolver.List(context.Background())
	if len(all) != len(modes.List())+1 {
		t.Fatalf("List returned %d Modes, want built-ins plus one user Mode", len(all))
	}
	found := false
	for _, mode := range all {
		if mode.ID == "mode-review" {
			found = true
			if mode.BuiltIn || !mode.Available {
				t.Fatalf("user Mode must be editable and available: %+v", mode)
			}
		}
		if mode.ID == modes.ModeChat && !mode.BuiltIn {
			t.Fatalf("built-in Mode lost its read-only marker: %+v", mode)
		}
	}
	if !found {
		t.Fatal("user Mode missing from the Mode chip list")
	}

	// The returned slice must be a copy: mutating it cannot change the catalog.
	all[0].Name = "changed"
	if modes.List()[0].Name == "changed" {
		t.Fatal("List leaked the built-in catalog")
	}
}

func TestResolverSelectsUserModeAndRejectsBuiltInCollision(t *testing.T) {
	resolver := modes.NewResolver(func(context.Context) ([]modes.Mode, error) {
		return userModes(), nil
	})
	selected, err := resolver.Select(context.Background(), "mode-review")
	if err != nil || selected.Name != "Review" || selected.BuiltIn {
		t.Fatalf("user Mode was not selected: %+v, %v", selected, err)
	}
	if _, err := resolver.Select(context.Background(), ""); err != nil {
		t.Fatalf("empty Mode ID should still select Chat: %v", err)
	}
	if _, err := resolver.Select(context.Background(), "missing"); !errors.Is(err, modes.ErrUnknownMode) {
		t.Fatalf("unknown Mode error = %v", err)
	}

	// A persisted Mode may not shadow a built-in: the catalog stays read-only.
	collision := modes.NewResolver(func(context.Context) ([]modes.Mode, error) {
		return []modes.Mode{{ID: modes.ModeChat, Name: "Fake chat", Available: true}}, nil
	})
	got, err := collision.Select(context.Background(), modes.ModeChat)
	if err != nil || !got.BuiltIn || got.Name != "Chat" {
		t.Fatalf("a user Mode shadowed a built-in: %+v, %v", got, err)
	}
}

func TestResolverFailsClosedWhenUserStoreFails(t *testing.T) {
	resolver := modes.NewResolver(func(context.Context) ([]modes.Mode, error) {
		return nil, errors.New("database down")
	})
	all := resolver.List(context.Background())
	if len(all) != len(modes.List()) {
		t.Fatalf("a failing user store changed the built-in list: %v", all)
	}
	if _, err := resolver.Select(context.Background(), "mode-review"); err == nil {
		t.Fatal("a user Mode was selected while its store failed")
	}
}
