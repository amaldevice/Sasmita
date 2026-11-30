package configfile_test

import (
	"context"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/configfile"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
)

func TestWebSearchSeedPrecedence(t *testing.T) {
	path := writeConfig(t, `{
	  "websearch": {
	    "providers": [
	      {"id":"tinysearch","apiKeyEnv":"TEST_WEB_KEY"},
	      {"id":"tavily","apiKeyEnv":"TEST_WEB_KEY"},
	      {"id":"exa","apiKey":"raw-secret"},
	      {"id":"searxng","baseUrl":"http://127.0.0.1:8888"},
	      {"id":"exa-mcp"},
	      {"id":"unknown"}
	    ]
	  }
	}`)
	t.Setenv("TEST_WEB_KEY", "from-env")
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if file.WebSearch == nil || len(file.WebSearch.Providers) != 4 {
		t.Fatalf("providers = %+v, want 4 after validation", file.WebSearch)
	}
	if file.WebSearch.Providers[0].SecretRef != "sasmita-websearch-tinysearch" {
		t.Fatalf("default secretRef = %q", file.WebSearch.Providers[0].SecretRef)
	}

	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	keys := &memorySecrets{values: map[string]string{}}
	// Existing Keychain value wins over the environment value.
	if err := keys.Put(context.Background(), "sasmita-websearch-tavily", "already-there"); err != nil {
		t.Fatal(err)
	}
	now := func() time.Time { return time.Unix(0, 0) }
	if err := configfile.SeedWebSearch(context.Background(), file, store, keys, now); err != nil {
		t.Fatal(err)
	}

	rows, err := store.ListWebSearchProviders(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want 4", len(rows))
	}
	order := []string{"tinysearch", "tavily", "searxng", "exa-mcp"}
	for i, want := range order {
		if rows[i].ID != want || rows[i].Position != i {
			t.Fatalf("row %d = %+v, want %s at %d", i, rows[i], want, i)
		}
	}
	for _, row := range rows {
		if row.SecretRef == "" {
			t.Fatalf("row %s has empty secretRef", row.ID)
		}
	}
	if got, _ := keys.Get(context.Background(), "sasmita-websearch-tinysearch"); got != "from-env" {
		t.Fatalf("tinysearch key = %q, want from-env", got)
	}
	if got, _ := keys.Get(context.Background(), "sasmita-websearch-tavily"); got != "already-there" {
		t.Fatalf("tavily key = %q, want existing Keychain value", got)
	}
	if _, err := keys.Get(context.Background(), "sasmita-websearch-exa"); err == nil {
		t.Fatal("raw apiKey provider should not have a stored key")
	}
}

func TestWebSearchSeedDoesNotOverwriteEditedRow(t *testing.T) {
	path := writeConfig(t, `{"websearch":{"providers":[{"id":"tavily","enabled":true}]}}`)
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sqlite.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	keys := &memorySecrets{values: map[string]string{}}
	now := func() time.Time { return time.Unix(0, 0) }
	if err := configfile.SeedWebSearch(context.Background(), file, store, keys, now); err != nil {
		t.Fatal(err)
	}
	row, err := store.GetWebSearchProvider(context.Background(), "tavily")
	if err != nil {
		t.Fatal(err)
	}
	row.Enabled = false
	if err := store.UpdateWebSearchProvider(context.Background(), row); err != nil {
		t.Fatal(err)
	}
	if err := configfile.SeedWebSearch(context.Background(), file, store, keys, now); err != nil {
		t.Fatal(err)
	}
	again, err := store.GetWebSearchProvider(context.Background(), "tavily")
	if err != nil {
		t.Fatal(err)
	}
	if again.Enabled {
		t.Fatal("config seed overwrote an edited provider row")
	}
}
