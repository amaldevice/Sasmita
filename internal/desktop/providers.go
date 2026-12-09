package desktop

import (
	"context"
	"errors"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// ProviderProfileDTO deliberately has no credential or secret-reference field:
// neither may ever cross IPC (TAD §15.6).
// Auth and Headers are request shape, not credentials: validation refuses any
// credential header, so they may be shown and edited in Settings.
type ProviderProfileDTO struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	DisplayName string            `json:"displayName"`
	BaseURL     string            `json:"baseUrl"`
	Auth        string            `json:"auth"`
	Headers     map[string]string `json:"headers"`
	ACPAdapter  string            `json:"acpAdapter"`
	ACPCommand  string            `json:"acpCommand"`
	ACPModel    string            `json:"acpModel"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

type AddProviderProfileRequestDTO struct {
	Kind        string            `json:"kind"`
	DisplayName string            `json:"displayName"`
	BaseURL     string            `json:"baseUrl"`
	APIKey      string            `json:"apiKey"`
	Auth        string            `json:"auth"`
	Headers     map[string]string `json:"headers"`
	ACPAdapter  string            `json:"acpAdapter"`
	ACPCommand  string            `json:"acpCommand"`
	ACPModel    string            `json:"acpModel"`
}

// UpdateProviderProfileRequestDTO: a nil Auth or Headers keeps the stored value.
type UpdateProviderProfileRequestDTO struct {
	ID          string            `json:"id"`
	Kind        string            `json:"kind"`
	DisplayName string            `json:"displayName"`
	BaseURL     string            `json:"baseUrl"`
	APIKey      string            `json:"apiKey"`
	Auth        *string           `json:"auth"`
	Headers     map[string]string `json:"headers"`
	ACPAdapter  string            `json:"acpAdapter"`
	ACPCommand  string            `json:"acpCommand"`
	ACPModel    string            `json:"acpModel"`
}

type CapabilitiesDTO struct {
	Tools         string `json:"tools"`
	Vision        string `json:"vision"` // images
	AudioInput    string `json:"audioInput"`
	VideoInput    string `json:"videoInput"`
	ContextWindow *int64 `json:"contextWindow"`
}

type ModelInfoDTO struct {
	ID             string          `json:"id"`
	Capabilities   CapabilitiesDTO `json:"capabilities"`
	LimitedSupport bool            `json:"limitedSupport"`
}

type ConnectionResultDTO struct {
	OK      bool   `json:"ok"`
	Code    string `json:"code,omitempty"`
	Message string `json:"message"`
}

// ACPAgentCatalogDTO is one connectable ACP agent for Settings presets and
// the chat picker. Installed/Path come from a PATH lookup on this machine.
type ACPAgentCatalogDTO struct {
	Name           string `json:"name"`
	DisplayName    string `json:"displayName"`
	Binary         string `json:"binary"`
	Transport      string `json:"transport"`
	Installed      bool   `json:"installed"`
	Path           string `json:"path,omitempty"`
	InstallCommand string `json:"installCommand,omitempty"`
	SignInCommand  string `json:"signInCommand,omitempty"`
	DocsURL        string `json:"docsURL,omitempty"`
}

var errProvidersUnavailable = errors.New("provider profiles are not configured")

func (s *Service) AddProviderProfile(ctx context.Context, req AddProviderProfileRequestDTO) (ProviderProfileDTO, error) {
	if s.providers == nil {
		return ProviderProfileDTO{}, errProvidersUnavailable
	}
	p, err := s.providers.AddProviderProfile(ctx, domain.AddProviderProfileRequest{
		Kind: domain.ProviderKind(req.Kind), DisplayName: req.DisplayName,
		BaseURL: req.BaseURL, APIKey: req.APIKey,
		Auth: domain.AuthScheme(req.Auth), Headers: req.Headers,
		ACPAdapter: req.ACPAdapter, ACPCommand: req.ACPCommand, ACPModel: req.ACPModel,
	})
	if err != nil {
		return ProviderProfileDTO{}, err
	}
	return providerProfileDTO(*p), nil
}

func (s *Service) ListProviderProfiles(ctx context.Context) ([]ProviderProfileDTO, error) {
	if s.providers == nil {
		return nil, errProvidersUnavailable
	}
	profiles, err := s.providers.ListProviderProfiles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProviderProfileDTO, 0, len(profiles))
	for _, p := range profiles {
		out = append(out, providerProfileDTO(p))
	}
	return out, nil
}

func (s *Service) UpdateProviderProfile(ctx context.Context, req UpdateProviderProfileRequestDTO) (ProviderProfileDTO, error) {
	if s.providers == nil {
		return ProviderProfileDTO{}, errProvidersUnavailable
	}
	p, err := s.providers.UpdateProviderProfile(ctx, domain.UpdateProviderProfileRequest{
		ID: req.ID, Kind: domain.ProviderKind(req.Kind), DisplayName: req.DisplayName,
		BaseURL: req.BaseURL, APIKey: req.APIKey,
		Auth: authPtr(req.Auth), Headers: req.Headers,
		ACPAdapter: req.ACPAdapter, ACPCommand: req.ACPCommand, ACPModel: req.ACPModel,
	})
	if err != nil {
		return ProviderProfileDTO{}, err
	}
	return providerProfileDTO(*p), nil
}

func (s *Service) DeleteProviderProfile(ctx context.Context, id string) error {
	if s.providers == nil {
		return errProvidersUnavailable
	}
	return s.providers.DeleteProviderProfile(ctx, id)
}

func (s *Service) ListModels(ctx context.Context, profileID string) ([]ModelInfoDTO, error) {
	if s.providers == nil {
		return nil, errProvidersUnavailable
	}
	models, err := s.providers.ListModels(ctx, profileID)
	if err != nil {
		return nil, err
	}
	out := make([]ModelInfoDTO, 0, len(models))
	discovered := make(map[string]model.ModelCapabilities, len(models))
	for _, m := range models {
		out = append(out, ModelInfoDTO{
			ID: m.ID,
			Capabilities: CapabilitiesDTO{
				Tools: string(m.Capabilities.Tools), Vision: string(m.Capabilities.Vision),
				AudioInput: string(m.Capabilities.AudioInput), VideoInput: string(m.Capabilities.VideoInput),
				ContextWindow: m.Capabilities.ContextWindow,
			},
			LimitedSupport: m.LimitedSupport,
		})
		discovered[m.ID] = m.Capabilities
	}
	// The send gate can now use provider-reported capabilities without making
	// a request during a run. Configured values still win inside the appsvc.
	if s.svc != nil {
		s.svc.SetDiscoveredModelCapabilities(discovered)
	}
	return out, nil
}

func (s *Service) TestConnection(ctx context.Context, profileID string) (ConnectionResultDTO, error) {
	if s.providers == nil {
		return ConnectionResultDTO{}, errProvidersUnavailable
	}
	result, err := s.providers.TestConnection(ctx, profileID)
	if err != nil {
		return ConnectionResultDTO{}, err
	}
	return ConnectionResultDTO{OK: result.OK, Code: result.Code, Message: result.Message}, nil
}

// ListACPAgentCatalog returns the connectable ACP agents with install state.
func (s *Service) ListACPAgentCatalog(ctx context.Context) ([]ACPAgentCatalogDTO, error) {
	if s.providers == nil {
		return nil, errProvidersUnavailable
	}
	entries, err := s.providers.ListACPAgentCatalog(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ACPAgentCatalogDTO, 0, len(entries))
	for _, e := range entries {
		out = append(out, ACPAgentCatalogDTO{
			Name: e.Name, DisplayName: e.DisplayName, Binary: e.Binary,
			Transport: e.Transport, Installed: e.Installed, Path: e.Path,
			InstallCommand: e.InstallCommand, SignInCommand: e.SignInCommand, DocsURL: e.DocsURL,
		})
	}
	return out, nil
}

func authPtr(auth *string) *domain.AuthScheme {
	if auth == nil {
		return nil
	}
	scheme := domain.AuthScheme(*auth)
	return &scheme
}

func providerProfileDTO(p domain.ProviderProfile) ProviderProfileDTO {
	return ProviderProfileDTO{
		ID: p.ID, Kind: string(p.Kind), DisplayName: p.DisplayName,
		BaseURL: p.BaseURL, Auth: string(p.Auth), Headers: p.Headers,
		ACPAdapter: p.ACPAdapter, ACPCommand: p.ACPCommand, ACPModel: p.ACPModel,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
}
