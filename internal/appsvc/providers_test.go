package appsvc_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	"github.com/amaldevice/sasmita/internal/persistence/migrations"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/persistence/sqlite"
	"github.com/amaldevice/sasmita/internal/secrets"
)

// fakeSecrets is the swappable secrets port used by tests. Keys never reach
// the service's public results.
type fakeSecrets struct{ values map[string]string }

func newFakeSecrets() *fakeSecrets { return &fakeSecrets{values: map[string]string{}} }
func (f *fakeSecrets) Put(_ context.Context, ref, value string) error {
	f.values[ref] = value
	return nil
}
func (f *fakeSecrets) Get(_ context.Context, ref string) (string, error) {
	v, ok := f.values[ref]
	if !ok {
		return "", secrets.ErrNotFound
	}
	return v, nil
}
func (f *fakeSecrets) Delete(_ context.Context, ref string) error {
	delete(f.values, ref)
	return nil
}

func newProviderService(t *testing.T) (*appsvc.ProviderService, *sql.DB, *fakeSecrets) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	secretsStore := newFakeSecrets()
	svc := appsvc.NewProviderService(repositories.New(db), appsvc.ProviderServiceConfig{
		Secrets:    secretsStore,
		NewAdapter: adapters.New,
		NewID: func() string {
			return "profile-1"
		},
	})
	return svc, db, secretsStore
}

func TestListModelsPrefersConfiguredModels(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"live-model"},{"id":"orvix/auto","context_window":8000}]}`)
	}))
	defer srv.Close()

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
	if err := store.CreateProviderProfile(ctx, &domain.ProviderProfile{
		ID: "p1", Kind: domain.ProviderOpenAICompatible, DisplayName: "Configured",
		BaseURL: srv.URL, SecretRef: "ref-1", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	secretsStore := newFakeSecrets()
	_ = secretsStore.Put(ctx, "ref-1", "test-key")
	configured := model.ModelInfo{ID: "orvix/auto", Capabilities: model.ModelCapabilities{Tools: model.CapabilitySupported}}
	svc := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{
		Secrets: secretsStore, NewAdapter: adapters.New,
		Models: map[string][]model.ModelInfo{"p1": {configured}},
	})
	got, err := svc.ListModels(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != "orvix/auto" || got[0].Capabilities.Tools != model.CapabilitySupported || got[1].ID != "live-model" {
		t.Fatalf("merged models = %+v", got)
	}
}

const rawKey = "sk-raw-secret-must-never-persist"

func TestAddProviderProfilePersistsOnlyOpaqueSecretReference(t *testing.T) {
	ctx := context.Background()
	svc, db, secretStore := newProviderService(t)

	profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderAnthropicCompatible, DisplayName: "Anthropic",
		BaseURL: "https://api.anthropic.com", APIKey: rawKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if profile.SecretRef == "" || strings.Contains(profile.SecretRef, rawKey) {
		t.Fatalf("SecretRef = %q, must be an opaque reference", profile.SecretRef)
	}
	if got := secretStore.values[profile.SecretRef]; got != rawKey {
		t.Fatalf("secret store value = %q, want raw key held only by the store", got)
	}

	// No column and no row in the SQLite file may contain the raw key.
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM provider_profiles WHERE secret_ref LIKE '%sk-%'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("raw key was persisted in provider_profiles (rows = %d)", count)
	}
	var blob string
	if err := db.QueryRow(`SELECT group_concat(name || '=' || value) FROM (SELECT name, sql AS value FROM sqlite_master)`).Scan(&blob); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(blob, rawKey) {
		t.Fatal("raw key appeared in the SQLite schema")
	}

	listed, err := svc.ListProviderProfiles(ctx)
	if err != nil || len(listed) != 1 {
		t.Fatalf("ListProviderProfiles = %+v (err %v)", listed, err)
	}
	if strings.Contains(fmt.Sprint(listed), rawKey) {
		t.Fatalf("profile DTO leaked the key: %+v", listed)
	}
}

func TestListModelsShowsUnknownCapabilitiesInsteadOfGuessing(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("X-Api-Key"); got != rawKey {
			t.Errorf("x-api-key = %q", got)
		}
		fmt.Fprint(w, `{"data":[{"id":"model-a"},{"id":"model-b","context_window":200000,"supports_tools":true,"supports_vision":false}]}`)
	}))
	defer srv.Close()

	svc, _, _ := newProviderService(t)
	profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderAnthropicCompatible, DisplayName: "Anthropic Fake",
		BaseURL: srv.URL, APIKey: rawKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	models, err := svc.ListModels(ctx, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v", models)
	}
	if models[0].ID != "model-a" {
		t.Fatalf("model[0].ID = %q", models[0].ID)
	}
	if models[0].Capabilities.Tools != model.CapabilityUnknown ||
		models[0].Capabilities.Vision != model.CapabilityUnknown ||
		models[0].Capabilities.ContextWindow != nil {
		t.Fatalf("model-a capabilities were guessed: %+v", models[0].Capabilities)
	}
	if models[1].Capabilities.Tools != model.CapabilitySupported ||
		models[1].Capabilities.Vision != model.CapabilityUnsupported ||
		models[1].Capabilities.ContextWindow == nil || *models[1].Capabilities.ContextWindow != 200000 {
		t.Fatalf("model-b capabilities = %+v", models[1].Capabilities)
	}
	// The Anthropic-compatible adapter has no native audio or video input; it
	// reports both as unsupported rather than leaving the gate to guess.
	if models[0].Capabilities.AudioInput != model.CapabilityUnsupported ||
		models[0].Capabilities.VideoInput != model.CapabilityUnsupported ||
		models[1].Capabilities.AudioInput != model.CapabilityUnsupported ||
		models[1].Capabilities.VideoInput != model.CapabilityUnsupported {
		t.Fatalf("anthropic audio/video capabilities = %+v / %+v", models[0].Capabilities, models[1].Capabilities)
	}
}

func TestListModelsReadsLiveInputModalities(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"openrouter/auto","architecture":{"input_modalities":["text","image","audio","video"]}},{"id":"text-only","architecture":{"input_modalities":["text"]}}]}`)
	}))
	defer srv.Close()

	svc, _, _ := newProviderService(t)
	profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "OpenRouter",
		BaseURL: srv.URL, APIKey: rawKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	models, err := svc.ListModels(ctx, profile.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("models = %+v", models)
	}
	caps := models[0].Capabilities
	if caps.Vision != model.CapabilitySupported || caps.AudioInput != model.CapabilitySupported || caps.VideoInput != model.CapabilitySupported {
		t.Fatalf("live modalities = %+v, want image/audio/video supported", caps)
	}
	caps = models[1].Capabilities
	if caps.Vision != model.CapabilityUnsupported || caps.AudioInput != model.CapabilityUnsupported || caps.VideoInput != model.CapabilityUnsupported {
		t.Fatalf("text-only modalities = %+v, want all unsupported", caps)
	}
}

func TestListModelsConfiguredAudioVideoWinOverLive(t *testing.T) {
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"m","architecture":{"input_modalities":["text","image","audio","video"]}}]}`)
	}))
	defer srv.Close()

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
	if err := store.CreateProviderProfile(ctx, &domain.ProviderProfile{
		ID: "p1", Kind: domain.ProviderOpenAICompatible, DisplayName: "Configured",
		BaseURL: srv.URL, SecretRef: "ref-1", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	secretsStore := newFakeSecrets()
	_ = secretsStore.Put(ctx, "ref-1", "test-key")
	configured := model.ModelInfo{ID: "m", Capabilities: model.ModelCapabilities{
		Vision: model.CapabilityUnsupported, AudioInput: model.CapabilityUnsupported,
		VideoInput: model.CapabilityUnsupported,
	}}
	svc := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{
		Secrets: secretsStore, NewAdapter: adapters.New,
		Models: map[string][]model.ModelInfo{"p1": {configured}},
	})
	got, err := svc.ListModels(ctx, "p1")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Capabilities.AudioInput != model.CapabilityUnsupported ||
		got[0].Capabilities.VideoInput != model.CapabilityUnsupported ||
		got[0].Capabilities.Vision != model.CapabilityUnsupported {
		t.Fatalf("configured model did not win over live metadata: %+v", got)
	}
}

func TestTestConnectionPlainLanguageOutcomes(t *testing.T) {
	ctx := context.Background()
	success := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"m"}]}`)
	}))
	defer success.Close()
	badKey := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"type":"error","error":{"type":"authentication_error","message":"invalid api key"}}`)
	}))
	defer badKey.Close()
	unreachable := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	deadURL := unreachable.URL
	unreachable.Close()

	tests := []struct {
		name, baseURL, want string
		wantOK              bool
	}{
		{"success", success.URL, "Connected", true},
		{"bad key", badKey.URL, "API key was rejected", false},
		{"unreachable", deadURL, "Could not reach", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := newProviderService(t)
			profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
				Kind: domain.ProviderAnthropicCompatible, DisplayName: "Anthropic Fake",
				BaseURL: tc.baseURL, APIKey: rawKey,
			})
			if err != nil {
				t.Fatal(err)
			}
			result, err := svc.TestConnection(ctx, profile.ID)
			if err != nil {
				t.Fatal(err)
			}
			if result.OK != tc.wantOK || !strings.Contains(result.Message, tc.want) {
				t.Fatalf("result = %+v, want ok=%v and message containing %q", result, tc.wantOK, tc.want)
			}
			if strings.Contains(result.Message, rawKey) {
				t.Fatalf("result leaked the key: %+v", result)
			}
		})
	}
}

// The catalog is the connect-preset source of truth: registry names with
// the binary each would run, and install state from a PATH lookup. Listing
// agents must never spawn one.
func TestACPAgentCatalogDetectsInstalledBinaries(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("dummy executables on PATH need a POSIX shell environment")
	}
	binDir := t.TempDir()
	for _, name := range []string{"codex-acp", "claude"} {
		path := filepath.Join(binDir, name)
		if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", binDir)

	svc, _, _ := newProviderService(t)
	catalog, err := svc.ListACPAgentCatalog(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]domain.ACPAgentCatalogEntry, len(catalog))
	for _, entry := range catalog {
		byName[entry.Name] = entry
		if entry.Installed && entry.Path == "" {
			t.Fatalf("installed entry %q has no path: %+v", entry.Name, entry)
		}
	}
	for _, name := range []string{"codex-acp", "claude", "agy-acp", "gemini", "commandcode-acp"} {
		if _, ok := byName[name]; !ok {
			t.Fatalf("catalog missing %q (have %d entries)", name, len(catalog))
		}
	}
	if got := byName["codex-acp"]; !got.Installed || got.Transport != "acp-stdio" || !strings.HasSuffix(got.Path, "codex-acp") {
		t.Fatalf("codex-acp entry = %+v, want installed acp-stdio", got)
	}
	if got := byName["claude"]; !got.Installed || got.Transport != "cli" {
		t.Fatalf("claude entry = %+v, want installed cli", got)
	}
}

// A missing ACP binary and an unknown adapter name get stable codes the
// settings UI localizes, with the binary named in the fallback message.
func TestTestConnectionACPCodes(t *testing.T) {
	ctx := context.Background()

	svc, _, _ := newProviderService(t)
	missing, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "Missing Agent",
		ACPCommand: "/nonexistent/sasmita-test-acp-binary",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := svc.TestConnection(ctx, missing.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.OK || result.Code != domain.ConnectionACPMissingBin {
		t.Fatalf("missing binary result = %+v, want code %q", result, domain.ConnectionACPMissingBin)
	}
	if !strings.Contains(result.Message, "/nonexistent/sasmita-test-acp-binary") {
		t.Fatalf("missing binary message should name the binary: %+v", result)
	}

	svc, _, _ = newProviderService(t)
	unknown, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderACP, DisplayName: "Typo Agent", ACPAdapter: "no-such-agent-xyz",
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err = svc.TestConnection(ctx, unknown.ID)
	if err != nil {
		t.Fatal(err)
	}
	if result.OK || result.Code != domain.ConnectionACPUnknown {
		t.Fatalf("unknown adapter result = %+v, want code %q", result, domain.ConnectionACPUnknown)
	}
}

// The guided terminal wizard may only run fixed catalog commands: known
// agents resolve their official install/sign-in commands, anything else
// (unknown agent, unknown action, agent without that step) is rejected.
func TestACPAgentTerminalCommandResolution(t *testing.T) {
	svc, _, _ := newProviderService(t)

	cmd, err := svc.ACPAgentTerminalCommand("codex-acp", "install")
	if err != nil || !strings.Contains(cmd, "@agentclientprotocol/codex-acp") {
		t.Fatalf("codex-acp install = %q, %v", cmd, err)
	}
	cmd, err = svc.ACPAgentTerminalCommand("Codex-ACP", "signin")
	if err != nil || cmd != "codex login" {
		t.Fatalf("codex-acp signin = %q, %v", cmd, err)
	}
	if _, err := svc.ACPAgentTerminalCommand("no-such-agent", "install"); err == nil {
		t.Fatal("unknown agent should fail")
	}
	if _, err := svc.ACPAgentTerminalCommand("claude", "dance"); err == nil {
		t.Fatal("unknown action should fail")
	}
	if _, err := svc.ACPAgentTerminalCommand("kimi", "signin"); err == nil {
		t.Fatal("agent without a signin command should fail")
	}
	if _, err := svc.ACPAgentTerminalCommand("claude; rm -rf ~", "install"); err == nil {
		t.Fatal("free-form input should never resolve to a command")
	}
}

func TestProviderServiceValidatesInputAndDeletesSecret(t *testing.T) {
	ctx := context.Background()
	svc, _, secretStore := newProviderService(t)
	if _, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: "nonsense", DisplayName: "x", BaseURL: "https://x.test", APIKey: "k",
	}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("invalid kind error = %v", err)
	}
	if _, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "x", BaseURL: "not a url", APIKey: "k",
	}); !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("invalid base URL error = %v", err)
	}

	profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "OpenAI Fake",
		BaseURL: "https://api.openai.com", APIKey: rawKey,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProviderProfile(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := secretStore.values[profile.SecretRef]; ok {
		t.Fatal("secret remained in the store after profile deletion")
	}
}

// Local servers (Ollama, llama.cpp, LM Studio) need no key: the profile is
// stored without a Keychain item and requests carry no credential header.
func TestKeylessProfileSendsNoCredentialAndDeletesCleanly(t *testing.T) {
	ctx := context.Background()
	var auth []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = append(auth, r.Header.Get("Authorization")+r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"qwen3:8b"}]}`)
	}))
	defer srv.Close()

	svc, _, secretStore := newProviderService(t)
	profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "Ollama", BaseURL: srv.URL,
	})
	if err != nil {
		t.Fatalf("keyless profile rejected: %v", err)
	}
	if _, stored := secretStore.values[profile.SecretRef]; stored {
		t.Fatal("an empty key must not create a secret-store item")
	}
	models, err := svc.ListModels(ctx, profile.ID)
	if err != nil || len(models) != 1 {
		t.Fatalf("ListModels = %+v (err %v)", models, err)
	}
	result, err := svc.TestConnection(ctx, profile.ID)
	if err != nil || !result.OK {
		t.Fatalf("TestConnection = %+v (err %v)", result, err)
	}
	for _, got := range auth {
		if got != "" {
			t.Fatalf("keyless request sent a credential header %q", got)
		}
	}
	if err := svc.DeleteProviderProfile(ctx, profile.ID); err != nil {
		t.Fatalf("deleting a keyless profile: %v", err)
	}
}

// A real secret-store failure is still an error; only a missing item means "no key".
func TestSecretStoreFailureIsNotTreatedAsNoKey(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := newProviderServiceWithSecrets(t, failingSecrets{})
	if _, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "Locked", BaseURL: "http://127.0.0.1:1",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListModels(ctx, "profile-1"); err == nil || !strings.Contains(err.Error(), "read credential") {
		t.Fatalf("ListModels error = %v, want a credential read error", err)
	}
}

type failingSecrets struct{}

func (failingSecrets) Put(context.Context, string, string) error {
	return errors.New("keychain locked")
}
func (failingSecrets) Get(context.Context, string) (string, error) {
	return "", errors.New("keychain locked")
}
func (failingSecrets) Delete(context.Context, string) error { return errors.New("keychain locked") }

func newProviderServiceWithSecrets(t *testing.T, store secrets.Store) (*appsvc.ProviderService, *sql.DB, secrets.Store) {
	t.Helper()
	db, err := sqlite.Open(filepath.Join(t.TempDir(), "sasmita.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := migrations.Migrate(db); err != nil {
		t.Fatal(err)
	}
	svc := appsvc.NewProviderService(repositories.New(db), appsvc.ProviderServiceConfig{
		Secrets: store, NewAdapter: adapters.New, NewID: func() string { return "profile-1" },
	})
	return svc, db, store
}

// Azure OpenAI (v1 API) takes its key in api-key; gateways such as OpenRouter
// want extra headers. Both reach the wire, and the key still comes from the
// secret store only.
func TestProfileAuthSchemeAndHeadersReachTheWire(t *testing.T) {
	ctx := context.Background()
	var got http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"data":[{"id":"gpt-5.1"}]}`)
	}))
	defer srv.Close()

	svc, db, _ := newProviderService(t)
	profile, err := svc.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "Azure", BaseURL: srv.URL + "/openai/v1",
		APIKey: "azure-key", Auth: domain.AuthAPIKey, Headers: map[string]string{"X-Title": "Sasmita"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListModels(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if got.Get("Api-Key") != "azure-key" || got.Get("Authorization") != "" || got.Get("X-Title") != "Sasmita" {
		t.Fatalf("request headers = %v", got)
	}
	var stored string
	if err := db.QueryRow(`SELECT headers_json || auth FROM provider_profiles`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "azure-key") {
		t.Fatal("the key leaked into provider_profiles")
	}

	// Switching back to the default scheme keeps the headers unless told otherwise.
	def := domain.AuthDefault
	if _, err := svc.UpdateProviderProfile(ctx, domain.UpdateProviderProfileRequest{
		ID: profile.ID, DisplayName: "Azure", BaseURL: srv.URL + "/openai/v1", Auth: &def,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ListModels(ctx, profile.ID); err != nil {
		t.Fatal(err)
	}
	if got.Get("Authorization") != "Bearer azure-key" || got.Get("X-Title") != "Sasmita" {
		t.Fatalf("after update headers = %v", got)
	}
}

func TestProfileRejectsCredentialHeaders(t *testing.T) {
	svc, _, _ := newProviderService(t)
	_, err := svc.AddProviderProfile(context.Background(), domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "Gateway", BaseURL: "https://gw.example.test",
		Headers: map[string]string{"Authorization": "Bearer sk-in-plain-sqlite"},
	})
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("error = %v, want ErrInvalidArgument", err)
	}
	_, err = svc.AddProviderProfile(context.Background(), domain.AddProviderProfileRequest{
		Kind: domain.ProviderOpenAICompatible, DisplayName: "Gateway", BaseURL: "https://gw.example.test",
		Auth: "basic",
	})
	if !errors.Is(err, domain.ErrInvalidArgument) {
		t.Fatalf("unknown auth error = %v, want ErrInvalidArgument", err)
	}
}
