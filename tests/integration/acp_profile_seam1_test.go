package integration_test

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/configfile"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	acpwrap "github.com/amaldevice/sasmita/internal/model/adapters/acp"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"

	omniflowacp "github.com/Omniflow-id/Omniflow-ACP/pkg/acp"
	omniflowadapters "github.com/Omniflow-id/Omniflow-ACP/pkg/adapters"
)

// Seam 1: kind "acp" profile CRUD, validation, Doctor connection testing,
// ListModels delegation/fallback, and configfile seeding without a base URL.
func acpFixture(t *testing.T) (*repositories.Store, *appsvc.ProviderService) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(t.TempDir() + "/sasmita-acp.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	if v, err := migrations.Version(db); err != nil || v < 28 {
		t.Fatalf("migrated version = %d (err %v), want >= 28", v, err)
	}
	store := repositories.New(db)
	now := time.Now()
	newAdapter := func(cfg adapters.Config) (model.ModelProvider, error) {
		if cfg.Kind == model.ProviderACP {
			if strings.TrimSpace(cfg.ACPCommand) != "" {
				// Custom command path is resolved without spawning anything here:
				// return a mock so tests stay offline.
				return acpwrap.NewWithInner(omniflowadapters.NewMockAdapter(0), cfg.ACPModel), nil
			}
			if strings.TrimSpace(cfg.ACPAdapter) == "mock" {
				return acpwrap.NewWithInner(omniflowadapters.NewMockAdapter(0), cfg.ACPModel), nil
			}
			return adapters.New(cfg)
		}
		return adapters.New(cfg)
	}
	providers := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{
		Secrets: &memorySecrets{values: map[string]string{}}, Now: func() time.Time { return now }, NewAdapter: newAdapter,
	})
	_ = ctx
	return store, providers
}

func TestSeam1ACPValidation(t *testing.T) {
	_, providers := acpFixture(t)
	ctx := context.Background()
	if _, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP none",
	}); err == nil {
		t.Fatal("acp without adapter/command should be rejected")
	}
	if _, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP url", BaseURL: "https://x.test", ACPAdapter: "mock",
	}); err == nil {
		t.Fatal("acp with non-empty baseUrl should be rejected")
	}
	p, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP mock", ACPAdapter: "mock", ACPModel: "mock-fast",
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.ACPAdapter != "mock" || p.ACPModel != "mock-fast" || p.BaseURL != "" {
		t.Fatalf("persisted acp profile = %+v", p)
	}
	listed, err := providers.ListProviderProfiles(ctx)
	if err != nil || len(listed) != 1 || listed[0].ACPAdapter != "mock" {
		t.Fatalf("list = %+v (err %v)", listed, err)
	}
}

func TestSeam1ACPDoctorAndListModels(t *testing.T) {
	_, providers := acpFixture(t)
	ctx := context.Background()
	p, err := providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "ACP mock", ACPAdapter: "mock",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := providers.TestConnection(ctx, p.ID)
	if err != nil || !result.OK {
		t.Fatalf("TestConnection = %+v (err %v), want OK via Doctor", result, err)
	}
	models, err := providers.ListModels(ctx, p.ID)
	if err != nil || len(models) == 0 {
		t.Fatalf("ListModels mock = %+v (err %v), want live list", models, err)
	}
	for _, m := range models {
		if m.ID == "" || m.ID == "gpt-test" {
			t.Fatalf("live model leaks placeholder: %+v", m)
		}
	}
	// CLI-style adapter unknown to the mock path: use a registered CLI name
	// through the real registry resolution would spawn nothing on ListModels
	// (fallback only, Doctor would probe PATH). Here we assert the fallback
	// constructor directly so the test stays offline.
	fallback := acpwrap.NewWithInner(cliStyleStub{}, "my-model")
	infos, err := fallback.ListModels(ctx)
	if err != nil || len(infos) != 1 || infos[0].ID != "my-model" {
		t.Fatalf("cli fallback = %+v (err %v), want single my-model", infos, err)
	}
	emptyFallback := acpwrap.NewWithInner(cliStyleStub{}, "")
	infos, err = emptyFallback.ListModels(ctx)
	if err != nil || len(infos) != 1 || infos[0].ID != "default" || infos[0].ID == "gpt-test" {
		t.Fatalf("empty fallback = %+v (err %v), want single default", infos, err)
	}
	gptFallback := acpwrap.NewWithInner(cliStyleStub{}, "gpt-test")
	infos, err = gptFallback.ListModels(ctx)
	if err != nil || len(infos) != 1 || infos[0].ID == "gpt-test" {
		t.Fatalf("gpt-test must never leak to the adapter: %+v (err %v)", infos, err)
	}
}

// cliStyleStub is a CLI-transport adapter without ListModels.
type cliStyleStub struct{}

func (cliStyleStub) Name() string { return "stub-cli" }

func (cliStyleStub) Capabilities() omniflowacp.Capabilities {
	return omniflowadapters.NewMockAdapter(0).Capabilities()
}

func (cliStyleStub) Doctor(ctx context.Context) omniflowacp.HealthStatus {
	return omniflowadapters.NewMockAdapter(0).Doctor(ctx)
}

func (cliStyleStub) InitSession(ctx context.Context, opts omniflowacp.SessionOptions) (*omniflowacp.Session, error) {
	return omniflowadapters.NewMockAdapter(0).InitSession(ctx, opts)
}

func (cliStyleStub) SendPrompt(ctx context.Context, s *omniflowacp.Session, r omniflowacp.Request) (<-chan omniflowacp.Event, error) {
	return omniflowadapters.NewMockAdapter(0).SendPrompt(ctx, s, r)
}

func (cliStyleStub) Cancel(ctx context.Context, id string) error { return nil }

func (cliStyleStub) CloseSession(ctx context.Context, id string) error { return nil }

func TestSeam1ACPConfigfileSeeding(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	db, err := sqlite.Open(t.TempDir() + "/sasmita-acp-seed.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := repositories.New(db)
	dir := t.TempDir()
	cfgJSON := `{"providers":{"codex":{"name":"Codex ACP","kind":"acp","acpAdapter":"codex-acp","acpModel":"gpt-5"}}}`
	path := dir + "/config.json"
	if err := writeTestFile(path, cfgJSON); err != nil {
		t.Fatal(err)
	}
	file, err := configfile.Load(path)
	if err != nil {
		t.Fatalf("Load acp config without baseUrl: %v", err)
	}
	mem := &memorySecrets{values: map[string]string{}}
	now := time.Now()
	if err := configfile.Seed(ctx, file, store, mem, func() time.Time { return now }); err != nil {
		t.Fatal(err)
	}
	got, err := store.GetProviderProfile(ctx, "codex")
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != domain.ProviderACP || got.ACPAdapter != "codex-acp" || got.ACPModel != "gpt-5" {
		t.Fatalf("seeded = %+v", got)
	}
}

func writeTestFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}
