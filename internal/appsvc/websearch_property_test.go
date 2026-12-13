package appsvc_test

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"testing/quick"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

type emptySecrets struct{}

func (emptySecrets) Get(context.Context, string) (string, error) { return "", nil }
func (emptySecrets) Put(context.Context, string, string) error   { return nil }
func (emptySecrets) Delete(context.Context, string) error        { return nil }

// Property for commit 030c49f: ChainHash must change whenever a websearch
// provider's enabled state, secret ref, or BaseURL (e.g. SearXNG URL) changes.
func TestPropertyWebSearchChainHashReflectsBaseURLAndConfig(t *testing.T) {
	prop := func(portA, portB uint16, enabledA, enabledB bool, refA, refB string) bool {
		urlA := fmt.Sprintf("http://127.0.0.1:%d", 1024+int(portA%50000))
		urlB := fmt.Sprintf("http://127.0.0.1:%d", 1024+int(portB%50000))
		if urlA == urlB && enabledA == enabledB && refA == refB {
			return true
		}

		ctx := context.Background()
		hashFor := func(baseURL string, enabled bool, secretRef string) (string, error) {
			db, err := sqlite.Open(filepath.Join(t.TempDir(), "s.db"))
			if err != nil {
				return "", err
			}
			defer db.Close()
			if err := migrations.Migrate(db); err != nil {
				return "", err
			}
			store := repositories.New(db)
			now := time.Now().UTC()
			if err := store.CreateWebSearchProvider(ctx, &domain.WebSearchProvider{
				ID: "searxng", Position: 5, Enabled: enabled, SecretRef: secretRef,
				BaseURL: baseURL, CreatedAt: now, UpdatedAt: now,
			}); err != nil {
				return "", err
			}
			svc := appsvc.NewWebSearchService(store, emptySecrets{})
			if err := svc.Refresh(ctx); err != nil {
				return "", err
			}
			return svc.ChainHash(), nil
		}

		h1, err1 := hashFor(urlA, enabledA, refA)
		h2, err2 := hashFor(urlB, enabledB, refB)
		if err1 != nil || err2 != nil {
			return false
		}
		return h1 != "" && h2 != "" && h1 != h2
	}
	if err := quick.Check(prop, &quick.Config{MaxCount: 25}); err != nil {
		t.Fatal(err)
	}
}
