package configfile_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/configfile"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"github.com/amaldevice/sasmita/internal/secrets"
)

type memorySecrets struct{ values map[string]string }

func (m *memorySecrets) Put(_ context.Context, ref, value string) error {
	m.values[ref] = value
	return nil
}
func (m *memorySecrets) Get(_ context.Context, ref string) (string, error) {
	v, ok := m.values[ref]
	if !ok {
		return "", secrets.ErrNotFound
	}
	return v, nil
}
func (m *memorySecrets) Delete(_ context.Context, ref string) error {
	delete(m.values, ref)
	return nil
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadDefaultsAndModels(t *testing.T) {
	path := writeConfig(t, `{
	  "providers": {
	    "orvix": {
	      "baseUrl": "https://api.orvix.id/v1",
	      "secretRef": "orvix",
	      "models": [{"id": "orvix/auto", "supportsTools": true}]
	    }
	  }
	}`)
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	p := file.Providers["orvix"]
	if p.Name != "orvix" || p.Kind != "openai-compatible" {
		t.Fatalf("defaults = %q/%q", p.Name, p.Kind)
	}
	models := file.Models()["orvix"]
	if len(models) != 1 || models[0].ID != "orvix/auto" || models[0].Capabilities.Tools != model.CapabilitySupported {
		t.Fatalf("models = %+v", models)
	}
}

func TestLimitedSupportConfigMarksModel(t *testing.T) {
	path := writeConfig(t, `{
	  "providers": {
	    "p1": {
	      "baseUrl": "https://x.test/v1",
	      "models": [{"id": "gpt-lite", "limitedSupport": true}]
	    }
	  }
	}`)
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	models := file.Models()["p1"]
	if len(models) != 1 || models[0].ID != "gpt-lite" || !models[0].LimitedSupport {
		t.Fatalf("models = %+v, want the configured limited-support flag", models)
	}
}

func TestConfigSupportsAudioAndVideoNextToVision(t *testing.T) {
	path := writeConfig(t, `{
	  "providers": {
	    "p1": {
	      "baseUrl": "https://x.test/v1",
	      "models": [{"id": "m", "supportsVision": true, "supportsAudio": false, "supportsVideo": true}]
	    }
	  }
	}`)
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	models := file.Models()["p1"]
	if len(models) != 1 {
		t.Fatalf("models = %+v", models)
	}
	caps := models[0].Capabilities
	if caps.Vision != model.CapabilitySupported ||
		caps.AudioInput != model.CapabilityUnsupported ||
		caps.VideoInput != model.CapabilitySupported {
		t.Fatalf("capabilities = %+v, want vision supported, audio unsupported, video supported", caps)
	}

	// A model with no capability fields must stay unknown, never guessed.
	path = writeConfig(t, `{"providers":{"p1":{"baseUrl":"https://x.test/v1","models":[{"id":"unknown"}]}}}`)
	file, err = configfile.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	caps = file.Models()["p1"][0].Capabilities
	if caps.Vision != model.CapabilityUnknown || caps.AudioInput != model.CapabilityUnknown || caps.VideoInput != model.CapabilityUnknown {
		t.Fatalf("unconfigured capabilities = %+v, want all unknown", caps)
	}
}

func TestLoadRejectsRawAPIKey(t *testing.T) {
	path := writeConfig(t, `{"providers":{"x":{"baseUrl":"https://x.test/v1","apiKey":"secret"}}}`)
	if _, err := configfile.Load(path); err == nil {
		t.Fatal("raw apiKey was accepted")
	}
}

func TestResolvePathEnvOverride(t *testing.T) {
	t.Setenv(configfile.EnvPath, "/tmp/custom-sasmita.json")
	if got := configfile.ResolvePath("/config/dir"); got != "/tmp/custom-sasmita.json" {
		t.Fatalf("path = %q", got)
	}
}

func TestSeedCreatesMissingProfileAndCopiesEnvKey(t *testing.T) {
	path := writeConfig(t, `{
	  "providers": {
	    "orvix": {
	      "name": "Orvix",
	      "baseUrl": "https://api.orvix.id/v1",
	      "secretRef": "orvix",
	      "apiKeyEnv": "TEST_ORVIX_KEY"
	    }
	  }
	}`)
	t.Setenv("TEST_ORVIX_KEY", "from-env")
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
	if err := configfile.Seed(context.Background(), file, store, keys, now); err != nil {
		t.Fatal(err)
	}
	profile, err := store.GetProviderProfile(context.Background(), "orvix")
	if err != nil {
		t.Fatal(err)
	}
	if profile.SecretRef != "orvix" || profile.BaseURL != "https://api.orvix.id/v1" {
		t.Fatalf("profile = %+v", profile)
	}
	if got, _ := keys.Get(context.Background(), "orvix"); got != "from-env" {
		t.Fatalf("key = %q", got)
	}
	// A second seed must not overwrite an existing profile.
	profile.DisplayName = "Edited by user"
	if err := store.UpdateProviderProfile(context.Background(), profile); err != nil {
		t.Fatal(err)
	}
	if err := configfile.Seed(context.Background(), file, store, keys, now); err != nil {
		t.Fatal(err)
	}
	again, _ := store.GetProviderProfile(context.Background(), "orvix")
	if again.DisplayName != "Edited by user" {
		t.Fatalf("seed overwrote user edit: %+v", again)
	}
}

func TestLoadAndSeedAuthAndHeaders(t *testing.T) {
	path := writeConfig(t, `{
	  "providers": {
	    "azure": {
	      "baseUrl": "https://res.openai.azure.com/openai/v1",
	      "auth": "api-key",
	      "headers": {"X-Title": "Sasmita"}
	    }
	  }
	}`)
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
	if err := configfile.Seed(context.Background(), file, store, &memorySecrets{values: map[string]string{}}, time.Now); err != nil {
		t.Fatal(err)
	}
	p, err := store.GetProviderProfile(context.Background(), "azure")
	if err != nil || p.Auth != "api-key" || p.Headers["X-Title"] != "Sasmita" {
		t.Fatalf("seeded profile = %+v (err %v)", p, err)
	}
}

func TestLoadRejectsUnknownAuthAndCredentialHeaders(t *testing.T) {
	for name, body := range map[string]string{
		"unknown auth":         `{"providers":{"x":{"baseUrl":"https://x.test/v1","auth":"basic"}}}`,
		"key in Authorization": `{"providers":{"x":{"baseUrl":"https://x.test/v1","headers":{"Authorization":"Bearer sk-1"}}}}`,
	} {
		if _, err := configfile.Load(writeConfig(t, body)); err == nil {
			t.Errorf("%s: config was accepted", name)
		}
	}
}
