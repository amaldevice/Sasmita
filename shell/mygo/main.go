// Command sasmita-desktop is the MyGo shell. Every call into the application
// goes through desktop.Bindings; swapping to the Wails-v3 fallback means
// replacing this module only.
package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/configfile"
	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/mcp"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/model/adapters"
	"github.com/amaldevice/sasmita/internal/model/adapters/openai"
	"github.com/amaldevice/sasmita/internal/paths"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
	"github.com/egoist/mygo"
)

type shellService struct {
	bindings    *desktop.Service
	app         *appsvc.Service
	attachments *media.Service
	data        *backup.Service
	mcp         *mcp.Manager
	live        liveReporter
	notifier    desktopNotifier
	tray        *shellTray
	webSearch   *appsvc.WebSearchService
}

func (s *shellService) CreateConversation(ctx context.Context, projectID, title, modeID string) (desktop.ConversationDTO, error) {
	return s.bindings.CreateConversation(ctx, projectID, title, modeID)
}

func (s *shellService) ListConversations(ctx context.Context, projectID, cursor string, limit int) (desktop.ConversationPageDTO, error) {
	return s.bindings.ListConversations(ctx, projectID, cursor, limit)
}

func (s *shellService) ListRecentConversations(ctx context.Context, cursor string, limit int) (desktop.ConversationPageDTO, error) {
	return s.bindings.ListRecentConversations(ctx, cursor, limit)
}

func (s *shellService) GetConversation(ctx context.Context, conversationID string) (desktop.ConversationDetailDTO, error) {
	return s.bindings.GetConversation(ctx, conversationID)
}

func (s *shellService) GetRunSnapshot(ctx context.Context, runID string) (desktop.RunSnapshotDTO, error) {
	return s.bindings.GetRunSnapshot(ctx, runID)
}

// UI blocks fetch large datasets through this bounded, read-only API instead
// of receiving them in the prompt.
func (s *shellService) GetUIData(ctx context.Context, ref string, limit int) (desktop.UIDataDTO, error) {
	return s.bindings.GetUIData(ctx, ref, limit)
}

func (s *shellService) SaveUIState(ctx context.Context, runID, blockID string, patch json.RawMessage) error {
	return s.bindings.SaveUIState(ctx, runID, blockID, patch)
}

func (s *shellService) CancelRun(ctx context.Context, runID string) error {
	return s.bindings.CancelRun(ctx, runID)
}

func (s *shellService) ListRuns(ctx context.Context, conversationID string) ([]desktop.RunDTO, error) {
	return s.bindings.ListRuns(ctx, conversationID)
}

// Connection commands. Keys are accepted here only to be handed to the keychain
// through the application service; they never appear in a response DTO.
func (s *shellService) AddProviderProfile(ctx context.Context, req desktop.AddProviderProfileRequestDTO) (desktop.ProviderProfileDTO, error) {
	return s.bindings.AddProviderProfile(ctx, req)
}

func (s *shellService) ListProviderProfiles(ctx context.Context) ([]desktop.ProviderProfileDTO, error) {
	return s.bindings.ListProviderProfiles(ctx)
}

func (s *shellService) UpdateProviderProfile(ctx context.Context, req desktop.UpdateProviderProfileRequestDTO) (desktop.ProviderProfileDTO, error) {
	return s.bindings.UpdateProviderProfile(ctx, req)
}

func (s *shellService) DeleteProviderProfile(ctx context.Context, id string) error {
	return s.bindings.DeleteProviderProfile(ctx, id)
}

func (s *shellService) ListModels(ctx context.Context, profileID string) ([]desktop.ModelInfoDTO, error) {
	return s.bindings.ListModels(ctx, profileID)
}

func (s *shellService) TestConnection(ctx context.Context, profileID string) (desktop.ConnectionResultDTO, error) {
	return s.bindings.TestConnection(ctx, profileID)
}

func (s *shellService) ListACPAgentCatalog(ctx context.Context) ([]desktop.ACPAgentCatalogDTO, error) {
	return s.bindings.ListACPAgentCatalog(ctx)
}

func (s *shellService) LaunchACPTerminal(ctx context.Context, agentName, action string) error {
	return s.bindings.LaunchACPTerminal(ctx, agentName, action)
}

func (s *shellService) ListWebSearchProviders(ctx context.Context) ([]desktop.WebSearchProviderDTO, error) {
	return s.bindings.ListWebSearchProviders(ctx)
}

func (s *shellService) UpdateWebSearchProvider(ctx context.Context, id string, req desktop.UpdateWebSearchProviderRequestDTO) (desktop.WebSearchProviderDTO, error) {
	return s.bindings.UpdateWebSearchProvider(ctx, id, req)
}

func (s *shellService) SetWebSearchEnabled(ctx context.Context, enabled bool) error {
	return s.bindings.SetWebSearchEnabled(ctx, enabled)
}

func (s *shellService) TestWebSearchProvider(ctx context.Context, id string) (desktop.ConnectionResultDTO, error) {
	return s.bindings.TestWebSearchProvider(ctx, id)
}

func (s *shellService) AdoptWebSearchEnv(ctx context.Context, id string) (desktop.WebSearchProviderDTO, error) {
	return s.bindings.AdoptWebSearchEnv(ctx, id)
}

func (s *shellService) DetectSearXNG(ctx context.Context) (bool, error) {
	return s.bindings.DetectSearXNG(ctx)
}

// Onboarding commands. Detection uses a short protocol-aware probe; example
// prompts are static data from internal/onboarding.
func (s *shellService) ListExamplePrompts(ctx context.Context) []desktop.ExamplePromptDTO {
	return s.bindings.ListExamplePrompts(ctx)
}

func (s *shellService) DetectLocalEndpoints(ctx context.Context) ([]desktop.LocalEndpointDTO, error) {
	return s.bindings.DetectLocalEndpoints(ctx)
}

func (s *shellService) RenameConversation(ctx context.Context, conversationID, title string) (desktop.ConversationDTO, error) {
	return s.bindings.RenameConversation(ctx, conversationID, title)
}

func (s *shellService) MoveConversation(ctx context.Context, conversationID, projectID string) (desktop.ConversationDTO, error) {
	return s.bindings.MoveConversation(ctx, conversationID, projectID)
}

func (s *shellService) DeleteConversation(ctx context.Context, conversationID string) error {
	return s.bindings.DeleteConversation(ctx, conversationID)
}

func (s *shellService) SearchConversations(ctx context.Context, query string, limit int) ([]desktop.SearchResultDTO, error) {
	return s.bindings.SearchConversations(ctx, query, limit)
}

func (s *shellService) ListProjects(ctx context.Context) ([]desktop.ProjectDTO, error) {
	return s.bindings.ListProjects(ctx)
}

func (s *shellService) CreateProject(ctx context.Context, name string) (desktop.ProjectDTO, error) {
	return s.bindings.CreateProject(ctx, name)
}

func (s *shellService) GetProject(ctx context.Context, projectID string) (desktop.ProjectDTO, error) {
	return s.bindings.GetProject(ctx, projectID)
}

func (s *shellService) UpdateProject(ctx context.Context, projectID, name, rootURI, instructions string) (desktop.ProjectDTO, error) {
	return s.bindings.UpdateProject(ctx, projectID, name, rootURI, instructions)
}

func (s *shellService) DeleteProject(ctx context.Context, projectID string) error {
	return s.bindings.DeleteProject(ctx, projectID)
}

func (s *shellService) ImportProjectDocument(ctx context.Context, projectID, srcPath string) (desktop.ProjectDocumentDTO, error) {
	return s.bindings.ImportProjectDocument(ctx, projectID, srcPath)
}

func (s *shellService) ListProjectDocuments(ctx context.Context, projectID string) ([]desktop.ProjectDocumentDTO, error) {
	return s.bindings.ListProjectDocuments(ctx, projectID)
}

func (s *shellService) ReindexProjectDocument(ctx context.Context, documentID string) (desktop.ProjectDocumentDTO, error) {
	return s.bindings.ReindexProjectDocument(ctx, documentID)
}

func (s *shellService) DeleteProjectDocument(ctx context.Context, documentID string) error {
	return s.bindings.DeleteProjectDocument(ctx, documentID)
}

// Approval commands are bound by name: the inline card's decision buttons call
// shellService.ResolveApproval, and startup hydration calls
// shellService.ListPendingApprovals.
func (s *shellService) ListPendingApprovals(ctx context.Context, conversationID string) ([]desktop.ApprovalDTO, error) {
	return s.bindings.ListPendingApprovals(ctx, conversationID)
}

// ResolveApproval streams the auto-resumed attempt when the decision resumed
// an interrupted run (#230); with a live waiter it returns "" immediately and
// the run keeps streaming on its existing channel.
func (s *shellService) ResolveApproval(ctx context.Context, approvalID, decision, arguments string, events *mygo.Channel[domain.RunEvent]) (string, error) {
	handle, err := s.bindings.ResolveApproval(ctx, approvalID, decision, arguments)
	if err != nil || handle.RunID == "" {
		return "", err
	}
	return streamRun(ctx, handle, events)
}

// NotifyApproval is the one-way binding used by the renderer's focus-gated
// hook. The Go side checks frontmost state again, so a stale renderer cannot
// produce a notification while Sasmita is in the foreground.
func (s *shellService) NotifyApproval(ctx context.Context, title, body string) error {
	err := notifyApproval(s.notifier, title, body)
	if s.tray != nil {
		s.tray.Refresh(ctx)
	}
	return err
}

// CompactConversation is the user-requested compaction command; canonical
// history is never rewritten (GLOSSARY "compaction").
func (s *shellService) CompactConversation(ctx context.Context, conversationID string) (desktop.CompactionDTO, error) {
	return s.bindings.CompactConversation(ctx, conversationID)
}

// Diagnostics usage report. Hit-rate warnings live only in this command.
func (s *shellService) GetUsageReport(ctx context.Context) (desktop.UsageReportDTO, error) {
	return s.bindings.GetUsageReport(ctx)
}

// streamRun forwards RunEvents through a typed MyGo channel. The method stays
// pending until a terminal event, so the channel is never closed early.
func streamRun(ctx context.Context, handle desktop.RunHandleDTO, events *mygo.Channel[domain.RunEvent]) (string, error) {
	for {
		select {
		case ev, ok := <-handle.Events:
			if !ok {
				return handle.RunID, nil
			}
			if err := events.Send(ev); err != nil {
				handle.Abort()
				return handle.RunID, err
			}
			if ev.Type == domain.EventRunCompleted || ev.Type == domain.EventRunFailed || ev.Type == domain.EventRunCancelled {
				return handle.RunID, nil
			}
		case <-ctx.Done():
			// A disconnected UI must not kill an in-flight run; CancelRun is
			// the explicit cancellation command (TAD §14.3).
			return handle.RunID, ctx.Err()
		}
	}
}

// StartRun streams RunEvents through a typed MyGo channel.
func (s *shellService) StartRun(ctx context.Context, req desktop.StartRunRequestDTO, events *mygo.Channel[domain.RunEvent]) (string, error) {
	handle, err := s.bindings.StartRun(ctx, req)
	if err != nil {
		return "", err
	}
	return streamRun(ctx, handle, events)
}

// ResumeRun continues an interrupted run as a new attempt tied to the original.
func (s *shellService) ResumeRun(ctx context.Context, runID string, events *mygo.Channel[domain.RunEvent]) (string, error) {
	handle, err := s.bindings.ResumeRun(ctx, runID)
	if err != nil {
		return "", err
	}
	return streamRun(ctx, handle, events)
}

// The shipped model's input context. A zero budget would leave ShouldCompact
// inert no matter how well the compactor is tested in isolation (#24 review).
const inputBudgetTokens = 128_000

func appConfig(provider model.ModelProvider, modelRef, artifactsDir string, artifactService *artifacts.Service) appsvc.Config {
	return appsvc.Config{
		Provider:            provider,
		DefaultModel:        modelRef,
		EnableTools:         true,
		EnableSkills:        true,
		ArtifactsDir:        artifactsDir,
		Artifacts:           artifactService,
		InputBudgetTokens:   inputBudgetTokens,
		CompactionThreshold: 0.75,
	}
}

// defaultProvider is the shell's fallback adapter. Without a configured base
// URL it is inert; a run with a profile ID resolves its own adapter instead.
func defaultProvider(baseURL string) model.ModelProvider {
	if baseURL == "" {
		return adapters.Unconfigured{}
	}
	return openai.Adapter{
		BaseURL:    baseURL,
		APIKey:     os.Getenv("SASMITA_OPENAI_API_KEY"),
		ProviderID: "openai",
	}
}

func setup(shell *shellService) error {
	// One layout drives every data path, including the one-time migration from
	// the legacy user config directory (internal/paths).
	layout, err := paths.Ensure()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(layout.DB), 0o700); err != nil {
		return err
	}
	// One service owns the live handle and all data paths; backup and
	// restore use it so a swap never leaves stale handles behind (#77).
	data := backup.NewService(backup.Paths{
		DB:               layout.DB,
		Artifacts:        layout.Artifacts,
		Media:            layout.Media,
		AutomaticBackups: layout.AutomaticBackups,
	})
	// If this build has pending migrations, protect the current data first.
	// A failed snapshot stops startup before any migration (#78).
	db, err := data.OpenWithAutoSnapshot()
	if err != nil {
		return err
	}
	store := repositories.New(db)
	keyStore := secrets.NewKeychain()
	// MCP servers are opt-in and only spawn a process once a tool is used. The
	// manager is created before the app service so its cached tools can join
	// the discovery index before the provider tool list is frozen.
	mcpManager := mcp.NewManager(mcp.ManagerConfig{Store: store, Secrets: keyStore})
	// Tier 2 artifacts: payloads live next to the DB; metadata is mirrored into
	// it. The read-only scheme handler must be registered before any window.
	artifactStore := artifacts.NewStore(layout.Artifacts)
	artifactStore.DB = db
	artifactService := &artifacts.Service{Store: artifactStore}
	if err := mygo.Protocol.Handle(artifacts.Scheme, artifacts.NewHandler(artifactStore)); err != nil {
		return err
	}
	// Imported media lives beside the artifacts, addressed by content hash.
	// The media:// route is read-only and serves previews by ID.
	mediaStore := media.NewStore(layout.Media, store)
	mediaService := media.NewService(mediaStore)
	if err := mygo.Protocol.Handle(media.Scheme, media.NewHandler(mediaStore)); err != nil {
		return err
	}
	shell.attachments = mediaService
	now := time.Now()
	// v1 has a single default Mode workspace; later tickets add project UI.
	_ = store.CreateProject(context.Background(), &domain.Project{
		ID: "p1", Name: "Default", CreatedAt: now, UpdatedAt: now,
	})

	baseURL := os.Getenv("SASMITA_OPENAI_BASE_URL")
	adapter := defaultProvider(baseURL)
	if baseURL == "" {
		// A fresh install has no provider yet. Keep the shell alive so
		// onboarding/Settings can add a profile; runs fail closed until then.
		log.Printf("No SASMITA_OPENAI_BASE_URL set; waiting for a provider profile from the UI.")
	}
	modelRef := os.Getenv("SASMITA_MODEL")
	if modelRef == "" {
		modelRef = "gpt-4o-mini"
	}
	artifactsDir := filepath.Join(os.TempDir(), "sasmita-artifacts")
	appCfg := appConfig(adapter, modelRef, artifactsDir, artifactService)
	// Project reference files live beside the DB, one docs/ tree per project
	// (<AppData>/projects/<id>/docs/); import fails closed without it (#177).
	projectsDir := filepath.Join(filepath.Dir(layout.DB), "projects")
	if err := os.MkdirAll(projectsDir, 0o700); err != nil {
		return err
	}
	appCfg.ProjectDocsDir = projectsDir
	appCfg.Media = mediaStore
	appCfg.MCPTools = mcpManager
	webSearch := appsvc.NewWebSearchService(store, keyStore)
	appCfg.WebSearch = webSearch
	appCfg.WebSearchUsage = webSearch
	shell.webSearch = webSearch
	app := appsvc.New(store, appCfg)
	// Runs left active by a previous process cannot still be executing here.
	if _, err := app.RecoverStaleRuns(context.Background()); err != nil {
		return err
	}
	file, err := configfile.Load(layout.Config)
	if err != nil {
		log.Printf("config %s: %v", layout.Config, err)
		file = nil
	}
	var configuredModels map[string][]model.ModelInfo
	if file != nil {
		configuredModels = file.Models()
		if err := configfile.Seed(context.Background(), file, store, keyStore, time.Now); err != nil {
			log.Printf("config seed: %v", err)
		}
		if err := configfile.SeedWebSearch(context.Background(), file, store, keyStore, time.Now); err != nil {
			log.Printf("websearch config seed: %v", err)
		}
	}
	// Models marked limited support by the S3 gate (via config) lose the
	// meta-tools and visual-first instructions on every run.
	limitedModels := make(map[string]bool)
	for _, infos := range configuredModels {
		for _, info := range infos {
			if info.LimitedSupport {
				limitedModels[info.ID] = true
			}
		}
	}
	app.SetLimitedSupportModels(limitedModels)
	// Configured modality capabilities win over provider metadata in the send
	// gate. Live values are added later when ListModels is called in Settings.
	configuredCaps := make(map[string]model.ModelCapabilities)
	for _, infos := range configuredModels {
		for _, info := range infos {
			configuredCaps[info.ID] = info.Capabilities
		}
	}
	app.SetConfiguredModelCapabilities(configuredCaps)
	providerService := appsvc.NewProviderService(store, appsvc.ProviderServiceConfig{
		Secrets: keyStore,
		Models:  configuredModels,
	})
	if err := webSearch.Refresh(context.Background()); err != nil {
		log.Printf("websearch chain refresh: %v", err)
	}
	// A run carrying a profile ID resolves its base URL and keychain secret
	// from this service instead of using the shell's default adapter.
	app.SetProviderResolver(providerService.AdapterFor)
	bindings := desktop.NewServiceWithProviders(app, providerService)
	bindings.SetWebSearch(webSearch, store, keyStore)
	bindings.SetUIDataDir(artifactsDir)
	bindings.SetMedia(mediaService)
	bindings.SetBackup(data)
	// MCP servers are opt-in and only spawn a process once a tool is used.
	// The manager is created above so its tool set can be wired into appCfg.
	bindings.SetMCP(mcpManager)
	shell.bindings = bindings
	shell.app = app
	shell.data = data
	shell.mcp = mcpManager
	return nil
}

// shutdownMCP terminates every local MCP process on app exit.
func shutdownMCP(shell *shellService) {
	if shell.mcp != nil {
		_ = shell.mcp.Close()
	}
}

func main() {
	shell := &shellService{}
	mygo.Bind(shell)
	mygo.App.WhenReady(func() {
		if err := setup(shell); err != nil {
			log.Printf("Sasmita setup failed: %v", err)
			return
		}
		win := mygo.NewWindow(mygo.WindowOptions{
			Title: "Sasmita", URL: "/",
			Width: 1280, Height: 860, MinWidth: 900, MinHeight: 620,
		})
		if err := installShellMenu(shell, win); err != nil {
			log.Printf("Sasmita menu/tray setup failed: %v", err)
		}
		shell.notifier = mygoNotifier{window: win}
		// MyGo v0.10 treats custom schemes as trusted in the main frame.
		// NavigateEvent has no frame flag; iframe loads of artifact:// are not
		// user-initiated, so blocking user-initiated ones keeps inline
		// artifacts working while stopping link clicks out of the trusted UI.
		win.Page().OnWillNavigate(func(e *mygo.NavigateEvent) {
			if e.UserInitiated && artifacts.RejectMainFrameNavigation(e.URL) != nil {
				log.Printf("blocked navigation to %s", e.URL)
				e.PreventDefault()
			}
		})
		startWatchdog(context.Background(), win.Page(), shell.app, &shell.live)
	})
	if err := mygo.App.Run(); err != nil {
		shutdownMCP(shell)
		log.Fatal(err)
	}
	shutdownMCP(shell)
}
