package artifacts_test

import (
	"bytes"
	"context"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"testing/quick"

	"github.com/amaldevice/sasmita/internal/artifacts"
)

type revOp struct {
	Kind  int // 0: valid Edit, 1: invalid Edit, 2: valid Rewrite, 3: invalid Rewrite
	Nonce int
}

type revProgram struct {
	Ops []revOp
}

func (revProgram) Generate(r *rand.Rand, _ int) reflect.Value {
	n := 1 + r.Intn(8)
	ops := make([]revOp, n)
	for i := range ops {
		ops[i] = revOp{Kind: r.Intn(4), Nonce: r.Intn(10000)}
	}
	return reflect.ValueOf(revProgram{Ops: ops})
}

// Bug fixes 4af752f / c249c7f: artifact revision attempts (valid and rejected)
// must be audited in exact order, Versions must remain strictly monotonic and
// immutable on disk, and Latest() must always point to the last valid version.
func TestPropertyArtifactVersionImmutabilityAndAttempts(t *testing.T) {
	err := quick.Check(func(prog revProgram) bool {
		dir := t.TempDir()
		store := artifacts.NewStore(dir)
		svc := artifacts.Service{Store: store}
		ctx := context.Background()

		marker := "BODY_TOKEN_0"
		art, err := svc.Create(ctx, artifacts.CreateInput{
			Source:     fmt.Sprintf("<!doctype html><html><body>%s</body></html>", marker),
			SourceKind: artifacts.SourceHTML,
		})
		if err != nil {
			return false
		}

		compiledPath := func(id string, num int) string {
			return filepath.Join(dir, id, fmt.Sprintf("v%d.compiled", num))
		}
		diskBytes := map[int][]byte{}
		if v1, err := art.Latest(); err != nil {
			return false
		} else {
			b, err := os.ReadFile(compiledPath(art.ID, v1.Number))
			if err != nil {
				return false
			}
			diskBytes[v1.Number] = b
		}

		expectedVersions := 1
		expectedAttempts := len(art.Attempts)
		latestValidNum := 1

		for i, op := range prog.Ops {
			var opErr error
			switch op.Kind {
			case 0: // valid edit
				nextMarker := fmt.Sprintf("BODY_TOKEN_%d_%d", i+1, op.Nonce)
				art, opErr = svc.Edit(ctx, art.ID, []artifacts.Edit{{Old: marker, New: nextMarker}})
				if opErr != nil {
					return false
				}
				marker = nextMarker
				expectedVersions++
				latestValidNum = expectedVersions
				vLatest, err := art.Latest()
				if err != nil || vLatest.Number != latestValidNum {
					return false
				}
				b, err := os.ReadFile(compiledPath(art.ID, vLatest.Number))
				if err != nil {
					return false
				}
				diskBytes[vLatest.Number] = b
			case 1: // invalid edit (missing match)
				_, opErr = svc.Edit(ctx, art.ID, []artifacts.Edit{{Old: "NON_EXISTENT_NEEDLE", New: "X"}})
				if opErr == nil {
					return false
				}
			case 2: // valid rewrite
				nextMarker := fmt.Sprintf("BODY_TOKEN_RW_%d_%d", i+1, op.Nonce)
				art, opErr = svc.Rewrite(ctx, art.ID, artifacts.RewriteInput{
					Source:     fmt.Sprintf("<!doctype html><html><body>%s</body></html>", nextMarker),
					SourceKind: artifacts.SourceHTML,
				})
				if opErr != nil {
					return false
				}
				marker = nextMarker
				expectedVersions++
				latestValidNum = expectedVersions
				vLatest, err := art.Latest()
				if err != nil || vLatest.Number != latestValidNum {
					return false
				}
				b, err := os.ReadFile(compiledPath(art.ID, vLatest.Number))
				if err != nil {
					return false
				}
				diskBytes[vLatest.Number] = b
			case 3: // invalid rewrite (empty source)
				_, opErr = svc.Rewrite(ctx, art.ID, artifacts.RewriteInput{
					Source:     "   ",
					SourceKind: artifacts.SourceHTML,
				})
				if opErr == nil {
					return false
				}
			}
			expectedAttempts++

			// Reload from store to verify persistence & immutability.
			reloaded, err := store.Load(art.ID)
			if err != nil {
				return false
			}
			if len(reloaded.Versions) != expectedVersions || len(reloaded.Attempts) != expectedAttempts {
				return false
			}
			curLatest, err := reloaded.Latest()
			if err != nil || curLatest.Number != latestValidNum {
				return false
			}
			for _, v := range reloaded.Versions {
				got, err := os.ReadFile(compiledPath(reloaded.ID, v.Number))
				if err != nil || !bytes.Equal(got, diskBytes[v.Number]) {
					return false
				}
			}
		}
		return true
	}, &quick.Config{MaxCount: 40})
	if err != nil {
		t.Fatal(err)
	}
}
