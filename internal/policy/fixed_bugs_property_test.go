package policy_test

import (
	"encoding/json"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/policy"
)

type policyProbe struct {
	ToolID    string
	HasRoots  bool
	PathKind  int // 0: inside root, 1: ../ escape, 2: outside abs path
	HasGrant  bool
	ModeIndex int
}

func (policyProbe) Generate(r *rand.Rand, _ int) reflect.Value {
	fileTools := []string{"read_project_file", "read_document"}
	return reflect.ValueOf(policyProbe{
		ToolID:    fileTools[r.Intn(len(fileTools))],
		HasRoots:  r.Intn(2) == 0,
		PathKind:  r.Intn(3),
		HasGrant:  r.Intn(2) == 0,
		ModeIndex: r.Intn(5),
	})
}

// Bug fix 615412e: reading/searching project paths must always Deny when
// Scope.Roots is empty or when the normalized path escapes project roots,
// regardless of Mode or grants.
func TestPropertyPolicyProjectPathScopeEnforcement(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "project")
	outside := filepath.Join(base, "outside.txt")
	inside := filepath.Join(root, "doc.txt")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(inside, []byte("ok"), 0o644)
	_ = os.WriteFile(outside, []byte("secret"), 0o644)

	modes := []policy.Mode{
		policy.ModeChat,
		policy.ModeRiset,
		policy.ModePenulisan,
		policy.ModeAnalisData,
		policy.ModeCoding,
	}
	eng := policy.New()

	err := quick.Check(func(p policyProbe) bool {
		var roots []string
		if p.HasRoots {
			roots = []string{root}
		}
		target := inside
		switch p.PathKind {
		case 1:
			target = "../outside.txt"
		case 2:
			target = outside
		}
		args, _ := json.Marshal(map[string]string{"path": target})
		dec := eng.Evaluate(policy.Request{
			ToolID:    p.ToolID,
			Arguments: args,
			Mode:      modes[p.ModeIndex],
			Scope:     policy.Scope{ProjectID: "proj-1", Roots: roots},
			Risk:      domain.ToolRisk("read_only"),
		}, p.HasGrant)

		if !p.HasRoots || p.PathKind != 0 {
			return dec.Outcome == policy.Deny
		}
		return dec.Outcome == policy.Allow
	}, &quick.Config{MaxCount: 150})
	if err != nil {
		t.Fatal(err)
	}
}
