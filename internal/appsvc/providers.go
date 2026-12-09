package appsvc

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	acpadapter "github.com/amaldevice/sasmita/internal/model/adapters/acp"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
)

// AdapterFactory builds a provider adapter for a profile. It is injectable so
// tests can supply a fake wire implementation.
type AdapterFactory func(cfg adapters.Config) (model.ModelProvider, error)

type ProviderServiceConfig struct {
	Secrets    secrets.Store
	NewAdapter AdapterFactory
	Now        func() time.Time
	NewID      func() string
	// Models is an optional seed keyed by profile ID. Configured models come
	// first in list order and override provider-reported entries with the same ID.
	Models map[string][]model.ModelInfo
}

// ProviderService owns the provider-profile use cases from TAD §14.1. It never
// holds a raw credential: keys are read from the secret port at request time.
type ProviderService struct {
	store *repositories.Store
	cfg   ProviderServiceConfig
}

func NewProviderService(store *repositories.Store, cfg ProviderServiceConfig) *ProviderService {
	if cfg.Secrets == nil {
		cfg.Secrets = secrets.NewKeychain()
	}
	if cfg.NewAdapter == nil {
		cfg.NewAdapter = adapters.New
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = randomID
	}
	return &ProviderService{store: store, cfg: cfg}
}

func validBaseURL(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

func validateProfile(kind domain.ProviderKind, displayName, baseURL string, auth domain.AuthScheme, headers map[string]string) error {
	if !kind.Valid() || strings.TrimSpace(displayName) == "" || !auth.Valid() {
		return domain.ErrInvalidArgument
	}
	if err := domain.ValidateProviderHeaders(headers); err != nil {
		return err
	}
	if kind == domain.ProviderACP {
		if strings.TrimSpace(baseURL) != "" {
			return domain.ErrInvalidArgument
		}
		return nil
	}
	if !validBaseURL(baseURL) {
		return domain.ErrInvalidArgument
	}
	return nil
}

func validateACPFields(kind domain.ProviderKind, acpAdapter, acpCommand string) error {
	if kind != domain.ProviderACP {
		return nil
	}
	if strings.TrimSpace(acpAdapter) == "" && strings.TrimSpace(acpCommand) == "" {
		return domain.ErrInvalidArgument
	}
	return nil
}

func (s *ProviderService) AddProviderProfile(ctx context.Context, req domain.AddProviderProfileRequest) (*domain.ProviderProfile, error) {
	if err := validateProfile(req.Kind, req.DisplayName, req.BaseURL, req.Auth, req.Headers); err != nil {
		return nil, err
	}
	if err := validateACPFields(req.Kind, req.ACPAdapter, req.ACPCommand); err != nil {
		return nil, err
	}
	id := s.cfg.NewID()
	ref := "sasmita-provider-" + id
	// A keyless profile (a local server) keeps its reference but no Keychain
	// item; adding a key later through UpdateProviderProfile fills it in.
	if req.APIKey != "" {
		if err := s.cfg.Secrets.Put(ctx, ref, req.APIKey); err != nil {
			return nil, err
		}
	}
	now := s.cfg.Now()
	p := &domain.ProviderProfile{
		ID: id, Kind: req.Kind, DisplayName: req.DisplayName,
		BaseURL: strings.TrimSpace(req.BaseURL), SecretRef: ref,
		Auth: req.Auth, Headers: req.Headers,
		ACPAdapter: strings.TrimSpace(req.ACPAdapter), ACPCommand: strings.TrimSpace(req.ACPCommand), ACPModel: strings.TrimSpace(req.ACPModel),
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.store.CreateProviderProfile(ctx, p); err != nil {
		s.cfg.Secrets.Delete(ctx, ref)
		return nil, err
	}
	return p, nil
}

func (s *ProviderService) ListProviderProfiles(ctx context.Context) ([]domain.ProviderProfile, error) {
	return s.store.ListProviderProfiles(ctx)
}

func (s *ProviderService) UpdateProviderProfile(ctx context.Context, req domain.UpdateProviderProfileRequest) (*domain.ProviderProfile, error) {
	p, err := s.store.GetProviderProfile(ctx, req.ID)
	if err != nil {
		return nil, err
	}
	kind := req.Kind
	if kind == "" {
		kind = p.Kind
	}
	auth, headers := p.Auth, p.Headers
	if req.Auth != nil {
		auth = *req.Auth
	}
	if req.Headers != nil {
		headers = req.Headers
	}
	if err := validateProfile(kind, req.DisplayName, req.BaseURL, auth, headers); err != nil {
		return nil, err
	}
	acpAdapter, acpCommand, acpModel := p.ACPAdapter, p.ACPCommand, p.ACPModel
	if kind == domain.ProviderACP {
		// Empty strings keep the stored value; callers clear by switching kind.
		if strings.TrimSpace(req.ACPAdapter) != "" || strings.TrimSpace(req.ACPCommand) != "" || strings.TrimSpace(req.ACPModel) != "" {
			if req.ACPAdapter != "" {
				acpAdapter = req.ACPAdapter
			}
			if req.ACPCommand != "" {
				acpCommand = req.ACPCommand
			}
			if req.ACPModel != "" {
				acpModel = req.ACPModel
			}
		}
		// Switching to acp without naming an adapter or command falls through
		// to validateACPFields below, which rejects empty adapter and command.
		if err := validateACPFields(kind, acpAdapter, acpCommand); err != nil {
			return nil, err
		}
	}
	if req.APIKey != "" {
		if err := s.cfg.Secrets.Put(ctx, p.SecretRef, req.APIKey); err != nil {
			return nil, err
		}
	}
	p.Kind, p.DisplayName, p.Auth, p.Headers = kind, req.DisplayName, auth, headers
	p.BaseURL, p.UpdatedAt = strings.TrimSpace(req.BaseURL), s.cfg.Now()
	p.ACPAdapter, p.ACPCommand, p.ACPModel = acpAdapter, acpCommand, acpModel
	if err := s.store.UpdateProviderProfile(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}

func (s *ProviderService) DeleteProviderProfile(ctx context.Context, id string) error {
	p, err := s.store.GetProviderProfile(ctx, id)
	if err != nil {
		return err
	}
	if err := s.store.DeleteProviderProfile(ctx, id); err != nil {
		return err
	}
	if err := s.cfg.Secrets.Delete(ctx, p.SecretRef); err != nil && !errors.Is(err, secrets.ErrNotFound) {
		return err
	}
	return nil
}

// AdapterFor resolves a profile to a live adapter: base URL from the profile,
// credential from the secret store at request time. It is the resolver passed
// to appsvc.Service so a StartRun can choose its adapter per run.
func (s *ProviderService) AdapterFor(ctx context.Context, profileID string) (model.ModelProvider, error) {
	p, err := s.store.GetProviderProfile(ctx, profileID)
	if err != nil {
		return nil, err
	}
	return s.adapterFor(ctx, p)
}

func (s *ProviderService) adapterFor(ctx context.Context, p *domain.ProviderProfile) (model.ModelProvider, error) {
	key, err := s.cfg.Secrets.Get(ctx, p.SecretRef)
	if errors.Is(err, secrets.ErrNotFound) {
		key, err = "", nil // keyless profile: the adapter sends no credential header
	}
	if err != nil {
		return nil, fmt.Errorf("read credential for %s: %w", p.DisplayName, err)
	}
	return s.cfg.NewAdapter(adapters.Config{
		Kind: string(p.Kind), BaseURL: p.BaseURL, APIKey: key, ProviderID: "profile-" + p.ID,
		Auth: string(p.Auth), Headers: p.Headers,
		ACPAdapter: p.ACPAdapter, ACPCommand: p.ACPCommand, ACPModel: p.ACPModel,
	})
}

// ListModels returns provider-reported capabilities. Values the provider did
// not report are returned as unknown, never guessed (TAD §9.1).
func (s *ProviderService) ListModels(ctx context.Context, profileID string) ([]model.ModelInfo, error) {
	p, err := s.store.GetProviderProfile(ctx, profileID)
	if err != nil {
		return nil, err
	}
	adapter, err := s.adapterFor(ctx, p)
	if err != nil {
		return nil, err
	}
	lister, ok := adapter.(model.ModelLister)
	if !ok {
		return nil, fmt.Errorf("provider %s cannot list models", p.Kind)
	}
	live, liveErr := lister.ListModels(ctx)
	configured := s.cfg.Models[profileID]
	if len(configured) == 0 {
		return live, liveErr
	}
	if liveErr != nil {
		return append([]model.ModelInfo(nil), configured...), nil
	}
	seen := make(map[string]bool, len(configured))
	out := append([]model.ModelInfo(nil), configured...)
	for _, info := range configured {
		seen[info.ID] = true
	}
	for _, info := range live {
		if !seen[info.ID] {
			out = append(out, info)
		}
	}
	return out, nil
}

// acpCatalog is the connectable-agent table behind Settings › Connections
// presets and the chat picker. Names and binaries mirror the Omniflow-ACP
// default registry; Sasmita keeps its own copy because the registry exposes
// only names and capabilities, not binaries. Subscription agents (Codex,
// Claude Code, Antigravity, …) authenticate inside their own binary under
// the user's login — Sasmita never performs or stores that sign-in.
var acpCatalog = []domain.ACPAgentCatalogEntry{
	{Name: "codex-acp", DisplayName: "Codex (ChatGPT subscription)", Binary: "codex-acp", Transport: "acp-stdio",
		InstallCommand: "npm install -g @agentclientprotocol/codex-acp", SignInCommand: "codex login",
		DocsURL: "https://zed.dev/docs/ai/external-agents"},
	{Name: "claude", DisplayName: "Claude Code", Binary: "claude", Transport: "cli",
		InstallCommand: "curl -fsSL https://claude.ai/install.sh | bash", SignInCommand: "claude",
		DocsURL: "https://code.claude.com/docs/en/setup"},
	{Name: "agy-acp", DisplayName: "Antigravity (subscription)", Binary: "agy", Transport: "acp-stdio",
		InstallCommand: "curl -fsSL antigravity.google/cli/install.sh | bash", SignInCommand: "agy",
		DocsURL: "https://antigravity.google/docs/cli/install"},
	{Name: "gemini", DisplayName: "Gemini CLI (API key)", Binary: "gemini", Transport: "acp-stdio",
		InstallCommand: "npm install -g @google/gemini-cli", SignInCommand: "gemini",
		DocsURL: "https://geminicli.com/docs/cli/acp-mode"},
	{Name: "commandcode-acp", DisplayName: "Command Code", Binary: "cmd", Transport: "acp-stdio",
		InstallCommand: "npm i -g command-code@latest", SignInCommand: "cmd login",
		DocsURL: "https://commandcode.ai/docs/quickstart"},
	{Name: "codex", DisplayName: "Codex CLI", Binary: "codex", Transport: "cli",
		InstallCommand: "npm install -g @openai/codex", SignInCommand: "codex login"},
	{Name: "agy", DisplayName: "Antigravity CLI", Binary: "agy", Transport: "cli",
		InstallCommand: "curl -fsSL antigravity.google/cli/install.sh | bash", SignInCommand: "agy"},
	{Name: "commandcode", DisplayName: "Command Code CLI", Binary: "cmd", Transport: "cli",
		InstallCommand: "npm i -g command-code@latest", SignInCommand: "cmd login"},
	{Name: "opencode-acp", DisplayName: "OpenCode (ACP)", Binary: "opencode", Transport: "acp-stdio",
		InstallCommand: "curl -fsSL https://opencode.ai/install | sh", SignInCommand: "opencode auth login"},
	{Name: "cursor", DisplayName: "Cursor", Binary: "cursor-agent", Transport: "acp-stdio",
		SignInCommand: "cursor-agent login", DocsURL: "https://docs.cursor.com/en/cli/overview"},
	{Name: "cline", DisplayName: "Cline", Binary: "cline", Transport: "acp-stdio",
		DocsURL: "https://docs.cline.bot/cline-cli/overview"},
	{Name: "qwen", DisplayName: "Qwen Code", Binary: "qwen", Transport: "acp-stdio",
		InstallCommand: "npm install -g @qwen-code/qwen-code", SignInCommand: "qwen"},
	{Name: "goose", DisplayName: "Goose", Binary: "goose", Transport: "acp-stdio",
		DocsURL: "https://block.github.io/goose/docs/quickstart"},
	{Name: "kimi", DisplayName: "Kimi", Binary: "kimi", Transport: "acp-stdio"},
	{Name: "grok-acp", DisplayName: "Grok (ACP)", Binary: "grok", Transport: "acp-stdio"},
	{Name: "dsh-acp", DisplayName: "DSH (ACP)", Binary: "dsh", Transport: "acp-stdio"},
	{Name: "opencode", DisplayName: "OpenCode", Binary: "opencode", Transport: "cli",
		InstallCommand: "curl -fsSL https://opencode.ai/install | sh", SignInCommand: "opencode auth login"},
	{Name: "grok", DisplayName: "Grok", Binary: "grok", Transport: "cli"},
	{Name: "dsh", DisplayName: "DSH", Binary: "dsh", Transport: "cli"},
	{Name: "omp", DisplayName: "Oh My Pi", Binary: "omp", Transport: "cli"},
	{Name: "pi", DisplayName: "Pi", Binary: "pi", Transport: "cli"},
}

// ListACPAgentCatalog returns every connectable ACP agent with its install
// state on this machine. Detection is a PATH lookup (after the same login
// PATH augmentation adapter resolution uses); nothing is spawned, so listing
// agents never starts an agent process.
func (s *ProviderService) ListACPAgentCatalog(ctx context.Context) ([]domain.ACPAgentCatalogEntry, error) {
	acpadapter.EnsureLoginPATH()
	out := make([]domain.ACPAgentCatalogEntry, 0, len(acpCatalog))
	for _, entry := range acpCatalog {
		entry.Installed, entry.Path = acpBinaryInstalled(entry)
		out = append(out, entry)
	}
	return out, nil
}

// Terminal actions the guided connect wizard may launch for a catalog agent.
const (
	ACPTerminalInstall = "install"
	ACPTerminalSignIn  = "signin"
)

// ACPAgentTerminalCommand resolves the fixed official command for a catalog
// agent action. Only catalog constants are returned — the wizard never runs
// free-form user input.
func (s *ProviderService) ACPAgentTerminalCommand(agentName, action string) (string, error) {
	key := strings.ToLower(strings.TrimSpace(agentName))
	for _, entry := range acpCatalog {
		if entry.Name != key {
			continue
		}
		switch action {
		case ACPTerminalInstall:
			if entry.InstallCommand != "" {
				return entry.InstallCommand, nil
			}
		case ACPTerminalSignIn:
			if entry.SignInCommand != "" {
				return entry.SignInCommand, nil
			}
		default:
			return "", fmt.Errorf("%w: unknown terminal action %q", domain.ErrInvalidArgument, action)
		}
		return "", fmt.Errorf("%w: agent %q has no %s command", domain.ErrInvalidArgument, entry.Name, action)
	}
	return "", fmt.Errorf("%w: unknown ACP agent %q", domain.ErrInvalidArgument, agentName)
}

func acpBinaryInstalled(entry domain.ACPAgentCatalogEntry) (bool, string) {
	if path, err := exec.LookPath(entry.Binary); err == nil {
		return true, path
	}
	// Cursor ships both cursor-agent and agent on PATH.
	if entry.Name == "cursor" {
		if path, err := exec.LookPath("agent"); err == nil {
			return true, path
		}
	}
	return false, ""
}

// acpBinaryName names the binary a profile would run, for plain-language
// install/sign-in hints. A custom command names itself; a known adapter
// names its catalog binary; anything else falls back to the adapter name.
func acpBinaryName(p *domain.ProviderProfile) string {
	if fields := strings.Fields(strings.TrimSpace(p.ACPCommand)); len(fields) > 0 {
		return fields[0]
	}
	for _, entry := range acpCatalog {
		if strings.EqualFold(entry.Name, strings.TrimSpace(p.ACPAdapter)) {
			return entry.Binary
		}
	}
	if name := strings.TrimSpace(p.ACPAdapter); name != "" {
		return name
	}
	return "the ACP agent"
}

func (s *ProviderService) probe(ctx context.Context, p *domain.ProviderProfile) error {
	adapter, err := s.adapterFor(ctx, p)
	if err != nil {
		return err
	}
	if checker, ok := adapter.(interface{ Doctor(context.Context) error }); ok && p.Kind == domain.ProviderACP {
		return checker.Doctor(ctx)
	}
	lister, ok := adapter.(model.ModelLister)
	if !ok {
		return fmt.Errorf("provider %s cannot list models", p.Kind)
	}
	_, err = lister.ListModels(ctx)
	return err
}

// TestConnection turns provider errors into plain language for the settings UI.
// Credentials never appear in the result.
func (s *ProviderService) TestConnection(ctx context.Context, profileID string) (domain.ConnectionResult, error) {
	p, err := s.store.GetProviderProfile(ctx, profileID)
	if err != nil {
		return domain.ConnectionResult{}, err
	}
	err = s.probe(ctx, p)
	switch {
	case err == nil:
		return domain.ConnectionResult{OK: true, Code: domain.ConnectionOK, Message: fmt.Sprintf("Connected to %s.", p.DisplayName)}, nil
	case errors.Is(err, model.ErrUnauthorized):
		return domain.ConnectionResult{OK: false, Code: domain.ConnectionUnauthorized, Message: fmt.Sprintf("The API key was rejected by %s. Check the key and try again.", p.DisplayName)}, nil
	case errors.Is(err, model.ErrUnreachable):
		host := p.BaseURL
		if u, parseErr := url.Parse(p.BaseURL); parseErr == nil && u.Host != "" {
			host = u.Host
		}
		return domain.ConnectionResult{OK: false, Code: domain.ConnectionUnreachable, Message: fmt.Sprintf("Could not reach %s. Check the base URL and your network.", host)}, nil
	case errors.Is(err, acpadapter.ErrACPMissingBinary):
		binary := acpBinaryName(p)
		return domain.ConnectionResult{OK: false, Code: domain.ConnectionACPMissingBin, Message: fmt.Sprintf("%s is not installed or not on PATH (looking for %s). Install it, then sign in by running it once in a terminal.", p.DisplayName, binary)}, nil
	case errors.Is(err, acpadapter.ErrACPAdapterUnknown):
		return domain.ConnectionResult{OK: false, Code: domain.ConnectionACPUnknown, Message: fmt.Sprintf("Unknown ACP adapter %q for %s. Pick a known agent or set a custom command.", strings.TrimSpace(p.ACPAdapter), p.DisplayName)}, nil
	case errors.Is(err, acpadapter.ErrACPNotReady):
		binary := acpBinaryName(p)
		return domain.ConnectionResult{OK: false, Code: domain.ConnectionACPNotReady, Message: fmt.Sprintf("%s is installed but not signed in or not responding. Sign in by running `%s` once in a terminal, then test again. (%s)", p.DisplayName, binary, strings.TrimSpace(err.Error()))}, nil
	default:
		return domain.ConnectionResult{OK: false, Code: domain.ConnectionError, Message: fmt.Sprintf("%s returned an error: %s", p.DisplayName, strings.TrimSpace(err.Error()))}, nil
	}
}
