// Package appsvc implements the user-facing use cases from TAD §14.1.
// Wire logic stays in internal/model/adapters, never here (ADR-0002).
package appsvc

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/amaldevice/sasmita/internal/agent"
	"github.com/amaldevice/sasmita/internal/artifacts"
	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/genui"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/modes"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/policy"
	"github.com/amaldevice/sasmita/internal/runtime"
	"github.com/amaldevice/sasmita/internal/tools"
	"github.com/amaldevice/sasmita/internal/tools/discovery"
	"github.com/amaldevice/sasmita/internal/usage"
)

const (
	defaultModel = "gpt-4o-mini"
	defaultMode  = "chat"
)

// ErrProviderUnavailable means a run named a provider profile but the service
// has no resolver (a chat-only shell). It fails before any message is stored.
var ErrProviderUnavailable = errors.New("provider profile resolution is not configured")

type Config struct {
	Provider         model.ModelProvider
	DefaultModel     string
	CoalesceSize     int
	CoalesceInterval time.Duration // 0 disables timer-based flushing
	Tools            []model.ToolDefinition
	// EnableTools opts a service into the built-in toolset (#22). Tool schemas
	// are frozen for the service lifetime; without it the wire is unchanged.
	EnableTools    bool
	ArtifactsDir   string
	WorkspaceRoots []string
	AttachedFiles  []string
	ToolOutputCap  int
	// Tables is the per-run in-memory database store used by query_table. A nil
	// value gets a fresh store; callers can supply one to share explicitly.
	Tables *tools.TableStore
	// Media is the app-owned image store. Image parts reference IDs there;
	// adapters resolve bytes only when encoding active context.
	Media *media.Store
	// WebSearch is the application-owned search chain exposed as a built-in tool.
	WebSearch      tools.WebSearchService
	WebSearchUsage tools.WebSearchUsageRecorder
	Agent          agent.Engine
	// Policy and Approvals wire the TAD §15.3 engine into the agent tool loop.
	// A nil Policy gets the default matrix; nil Approvals gets a SQLite-backed
	// coordinator sharing the store passed to New.
	Policy    *policy.Engine
	Approvals *runtime.ApprovalCoordinator
	// Artifacts opts the service into Tier 2 artifact commands and tools (#28).
	Artifacts *artifacts.Service
	// EnableSkills opts the service into the custom SKILL.md activation tools
	// (activate_skill, read_skill_resource, #179). A false value keeps the
	// seam nil so frozen tool lists and golden request bytes stay unchanged.
	EnableSkills bool
	// ProjectDocsDir is the managed base for per-project reference files
	// (<AppData>/projects). Document import fails closed when empty (#177).
	ProjectDocsDir string
	// ContextNote supplies dynamic information for the tail note on the new
	// user turn. It must never be placed in the static system instruction.
	ContextNote func() string
	// NoteSource is the delta-aware replacement for ContextNote. The builder
	// emits only what changed since the previous note (GLOSSARY "context note").
	NoteSource func() ctxlayout.NoteInput
	// InputBudgetTokens enables automatic compaction at Threshold (0.75 by
	// default) of the input budget; zero disables it.
	InputBudgetTokens   int
	CompactionThreshold float64
	KeepUserTurns       int
	Now                 func() time.Time
	NewID               func() string
	Runtime             *runtime.Manager
	// LimitedSupportModels are model IDs that failed the S3 gate (from config
	// or provider metadata). Such a run loses meta-tools and visual-first.
	LimitedSupportModels map[string]bool
	// MCPTools registers discovered MCP tools into the registry before the
	// discovery index is frozen. The shell wires this from mcp.Manager; nil
	// keeps the built-in tool list unchanged.
	MCPTools MCPToolRegistrar
}

// MCPToolRegistrar is the narrow capability appsvc needs from the MCP manager.
// Keeping it an interface avoids coupling the application service to the SDK.
type MCPToolRegistrar interface {
	RegisterTools(registry *tools.Registry) error
}

type Service struct {
	store        *repositories.Store
	cfg          Config
	builder      ctxlayout.Builder
	notes        *ctxlayout.NoteRegistry
	compactor    ctxlayout.Compactor
	runtime      *runtime.Manager
	approvals    *runtime.ApprovalCoordinator
	providerKind domain.ProviderKind
	providerFor  func(context.Context, string) (model.ModelProvider, error)
	genui        *genui.Store
	discovery    *discovery.Service
	registry     *tools.Registry
	tables       *tools.TableStore
	// modeResolver overlays persisted user Modes on the read-only catalog.
	modeResolver *modes.Resolver

	// skillsCache memoizes the last skill scan; see skills.go.
	skillsMu    sync.Mutex
	skillsCache *skillsScanCache

	limitedMu      sync.RWMutex
	limitedSupport map[string]bool

	// Capabilities declared in the JSON config win over provider metadata.
	// discovered holds values read from ListModels at settings time so the
	// send gate can use live metadata without making a request during a run.
	capabilityMu   sync.RWMutex
	configuredCaps map[string]model.ModelCapabilities
	discoveredCaps map[string]model.ModelCapabilities
}

// SetProviderResolver wires profile-based adapter resolution. The shell that
// owns provider profiles calls this once during setup; chat-only shells keep
// their single configured adapter.
func (s *Service) SetProviderResolver(resolve func(context.Context, string) (model.ModelProvider, error)) {
	s.providerFor = resolve
}

// RefreshTools re-reads the enabled MCP servers into the registry and rebuilds
// the discovery index. The frozen native tool list is untouched, so a running
// conversation keeps the tools it was frozen with; a conversation started
// after this call can discover and call the newly enabled tools (#139).
func (s *Service) RefreshTools() error {
	if s.registry == nil {
		return nil
	}
	if s.cfg.MCPTools != nil {
		if err := s.cfg.MCPTools.RegisterTools(s.registry); err != nil {
			return err
		}
	}
	if s.discovery != nil {
		s.discovery.RefreshIndex()
	}
	return nil
}

// SetLimitedSupportModels updates the S3 marking after config is loaded. The
// map is copied so later changes to the caller's map cannot affect a run.
func (s *Service) SetLimitedSupportModels(ids map[string]bool) {
	limited := make(map[string]bool, len(ids))
	for id, flagged := range ids {
		if flagged {
			limited[id] = true
		}
	}
	s.limitedMu.Lock()
	s.limitedSupport = limited
	s.limitedMu.Unlock()
}

func (s *Service) isLimitedSupport(modelRef string) bool {
	s.limitedMu.RLock()
	defer s.limitedMu.RUnlock()
	return s.limitedSupport[modelRef]
}

// SetConfiguredModelCapabilities seeds capabilities from the JSON config.
// Configured values are authoritative for the send gate and in the model list.
func (s *Service) SetConfiguredModelCapabilities(caps map[string]model.ModelCapabilities) {
	copied := copyCapabilities(caps)
	s.capabilityMu.Lock()
	s.configuredCaps = copied
	s.capabilityMu.Unlock()
}

// SetDiscoveredModelCapabilities records capabilities read from provider
// metadata. It never overrides a configured model.
func (s *Service) SetDiscoveredModelCapabilities(caps map[string]model.ModelCapabilities) {
	copied := copyCapabilities(caps)
	s.capabilityMu.Lock()
	for id := range s.configuredCaps {
		delete(copied, id)
	}
	s.discoveredCaps = copied
	s.capabilityMu.Unlock()
}

func copyCapabilities(caps map[string]model.ModelCapabilities) map[string]model.ModelCapabilities {
	out := make(map[string]model.ModelCapabilities, len(caps))
	for id, cap := range caps {
		out[id] = cap
	}
	return out
}

// capabilitiesFor returns the capability profile the send gate uses. A model
// with no recorded capabilities has every modality unknown, which proceeds.
func (s *Service) capabilitiesFor(modelRef string) model.ModelCapabilities {
	s.capabilityMu.RLock()
	defer s.capabilityMu.RUnlock()
	if caps, ok := s.configuredCaps[modelRef]; ok {
		return caps
	}
	return s.discoveredCaps[modelRef]
}

func New(store *repositories.Store, cfg Config) *Service {
	if cfg.Tables == nil {
		cfg.Tables = tools.NewTableStore()
	}
	if cfg.CoalesceSize <= 0 {
		cfg.CoalesceSize = 32
	}
	if cfg.DefaultModel == "" {
		cfg.DefaultModel = defaultModel
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.NewID == nil {
		cfg.NewID = randomID
	}
	if cfg.Approvals == nil {
		cfg.Approvals = runtime.NewApprovalCoordinator(store, cfg.Policy)
	}
	if ws, ok := cfg.WebSearch.(interface{ ChainHash() string }); ok && cfg.Approvals != nil {
		cfg.Approvals.SetWebSearchChainHash(ws.ChainHash)
	}
	var gen *genui.Store
	var disc *discovery.Service
	var registry *tools.Registry
	var skillSeam *skillLookupSeam
	if cfg.Agent == nil {
		if cfg.EnableTools {
			if cfg.EnableSkills {
				skillSeam = &skillLookupSeam{}
			}
			var skillLookup tools.SkillLookup
			if skillSeam != nil {
				skillLookup = skillSeam
			}
			registry = tools.New(tools.Config{
				ArtifactsDir: cfg.ArtifactsDir, WorkspaceRoots: cfg.WorkspaceRoots,
				AttachedFiles: cfg.AttachedFiles, OutputCap: cfg.ToolOutputCap,
				Search: store, NewID: cfg.NewID, Artifacts: cfg.Artifacts,
				WebSearch: cfg.WebSearch, WebSearchUsage: cfg.WebSearchUsage,
				ProjectDocs: projectDocSearchAdapter{store: store},
				Skills:      skillLookup,
			})
			// Tier 1 GenUI reuses #22's registry and tool engine. The host store
			// keeps validated specs out of the prompt and out of tool results.
			gen = genui.NewStore()
			registry.Register(genui.NewRenderTool(gen))
			registry.Register(genui.NewSkillTool())
			// Meta-tools join the frozen list before it is captured.
			// query_table is discovery-only: it stays out of the provider
			// tool list and is gated by Mode in discovery and policy.
			tools.RegisterQueryTable(registry, cfg.Tables)
			// MCP tools join the same index as built-ins. A broken server cache
			// must not stop the app from serving the built-in tools.
			if cfg.MCPTools != nil {
				if err := cfg.MCPTools.RegisterTools(registry); err != nil {
					log.Printf("MCP tool registration: %v", err)
				}
			}
			disc = discovery.New(registry, discovery.DispatcherConfig{})
			cfg.Tools = registry.Definitions()
		}
		cfg.Agent = agent.New(agent.Config{
			Provider: cfg.Provider, Media: cfg.Media, Tools: registry, GenUI: gen, NewID: cfg.NewID,
			States: store, Approvals: approvalGateAdapter{coordinator: cfg.Approvals},
			Discovery: disc,
		})
	}
	// Freeze tools for the lifetime of the service (one conversation per run).
	cfg.Tools = append([]model.ToolDefinition(nil), cfg.Tools...)
	if cfg.Runtime == nil {
		cfg.Runtime = runtime.NewManager()
	}
	// Undeclared providers keep every raw block (the pre-switch behaviour).
	var kind domain.ProviderKind
	if aware, ok := cfg.Provider.(model.ProviderKindAware); ok {
		kind = domain.ProviderKind(aware.ProviderKind())
	}
	builder := ctxlayout.Builder{Tools: cfg.Tools, Media: cfg.Media}
	limited := make(map[string]bool, len(cfg.LimitedSupportModels))
	for id, flagged := range cfg.LimitedSupportModels {
		if flagged {
			limited[id] = true
		}
	}
	svc := &Service{
		store:   store,
		cfg:     cfg,
		builder: builder,
		notes:   ctxlayout.NewNoteRegistry(),
		compactor: ctxlayout.Compactor{
			Provider:          cfg.Provider,
			Builder:           builder,
			InputBudgetTokens: cfg.InputBudgetTokens,
			Threshold:         cfg.CompactionThreshold,
			KeepUserTurns:     cfg.KeepUserTurns,
			NewID:             cfg.NewID,
			Now:               cfg.Now,
		},
		runtime:        cfg.Runtime,
		approvals:      cfg.Approvals,
		providerKind:   kind,
		genui:          gen,
		discovery:      disc,
		registry:       registry,
		tables:         cfg.Tables,
		modeResolver:   modes.NewResolver(userModeLister(store)),
		limitedSupport: limited,
	}
	if skillSeam != nil {
		skillSeam.svc = svc
	}
	return svc
}

func randomID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return strconv.FormatInt(time.Now().UnixNano(), 10)
	}
	return hex.EncodeToString(b[:])
}

func (s *Service) CreateConversation(ctx context.Context, projectID, title, modeID string) (*domain.Conversation, error) {
	// An empty project id is valid: the conversation is not in a project and
	// therefore has no folder to open (migrations/003_init.sql).
	if modeID == "" {
		modeID = defaultMode
	}
	now := s.cfg.Now()
	conv := &domain.Conversation{
		ID:           s.cfg.NewID(),
		ProjectID:    projectID,
		Title:        title,
		ActiveModeID: modeID,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	if err := s.store.CreateConversation(ctx, conv); err != nil {
		return nil, err
	}
	return conv, nil
}

func (s *Service) ListConversations(ctx context.Context, projectID, cursor string, limit int) ([]domain.Conversation, string, error) {
	return s.store.ListConversations(ctx, projectID, cursor, limit)
}

func (s *Service) ListRecentConversations(ctx context.Context, cursor string, limit int) ([]domain.Conversation, string, error) {
	return s.store.ListRecentConversations(ctx, cursor, limit)
}

// GetConversation returns the conversation together with its chat thread read
// model so the UI can rebuild state after a restart. Intermediate tool-pair
// Turns stay in the read model (#233): the thread renders each Turn's text,
// thinking, tool calls, and results separately and in order.
func (s *Service) GetConversation(ctx context.Context, id string) (*domain.ConversationDetail, error) {
	conv, err := s.store.GetConversation(ctx, id)
	if err != nil {
		return nil, err
	}
	canonical, err := s.store.ListMessages(ctx, id, 0)
	if err != nil {
		return nil, err
	}
	messages := make([]domain.Message, 0, len(canonical))
	for _, m := range canonical {
		if readableMessage(m) {
			messages = append(messages, m)
		}
	}
	// Attach each answer's usage from the run that produced it. This read path
	// never returns a hit-rate warning: that belongs to Diagnostics only.
	for i := range messages {
		m := &messages[i]
		if m.Role != domain.RoleAssistant || m.RunID == "" {
			continue
		}
		usages, err := s.store.ListUsage(ctx, m.RunID)
		if err != nil || len(usages) == 0 {
			continue
		}
		u := usages[len(usages)-1]
		view := usage.ViewOf(usage.Record{
			ProviderID: u.ProviderID, ModelID: u.ModelID,
			InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
			CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
			UncachedTokens: u.UncachedTokens, Estimated: u.Estimated,
			CostEstimate: u.CostEstimate,
			TTFTMs:       u.TTFTMs, GenerationMs: u.GenerationMs,
		})
		if run, err := s.store.GetRun(ctx, m.RunID); err == nil && run.FinishedAt != nil {
			view.DurationMs = run.FinishedAt.Sub(run.StartedAt).Milliseconds()
		}
		m.Usage = &view
	}
	return &domain.ConversationDetail{Conversation: *conv, Messages: messages}, nil
}

// readableMessage reports whether a canonical message has anything the chat
// thread can render: prose, reasoning, media, a UI block, or a tool block of
// an intermediate Turn (#233).
func readableMessage(m domain.Message) bool {
	for _, part := range m.Content {
		switch {
		case part.Type == "text" && (strings.TrimSpace(part.Text) != "" || len(part.Raw) > 0):
			return true
		case part.Type == domain.PartReasoning && strings.TrimSpace(part.Text) != "":
			return true
		case (part.Type == "tool_use" || part.Type == "tool_result") && len(part.Raw) > 0:
			return true
		case part.Type == "ui_block" && len(part.Raw) > 0:
			return true
		case domain.IsMedia(part):
			return true
		}
	}
	return false
}

// ListRuns exposes run lifecycle state so the UI can offer Continue after an
// interrupted run is recovered at startup.
func (s *Service) ListRuns(ctx context.Context, conversationID string) ([]domain.Run, error) {
	runs, err := s.store.ListRuns(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		s.enrichRun(ctx, &runs[i])
	}
	return runs, nil
}

// HasExecutingRuns reports whether any run could still do work right now.
// Paused runs have no goroutine (pause cancels it), so they do not block a
// restore; every other active status is either executing or blocked inside
// the run loop. Restore closes the live database handle, which would strand
// such a run on a closed handle, so the shell refuses to swap under it.
func (s *Service) HasExecutingRuns(ctx context.Context) (bool, error) {
	runs, err := s.store.ListActiveRuns(ctx)
	if err != nil {
		return false, err
	}
	for _, run := range runs {
		if run.Status != domain.RunPaused {
			return true, nil
		}
	}
	return false, nil
}

// RenameConversation changes only the title; canonical history is untouched.
func (s *Service) RenameConversation(ctx context.Context, id, title string) (*domain.Conversation, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		return nil, domain.ErrInvalidArgument
	}
	if err := s.store.RenameConversation(ctx, id, title, s.cfg.Now()); err != nil {
		return nil, err
	}
	return s.store.GetConversation(ctx, id)
}

// MoveConversation associates a conversation with a project. domain.NoProjectID
// removes the association; such conversations have no folder access.
func (s *Service) MoveConversation(ctx context.Context, id, projectID string) (*domain.Conversation, error) {
	if err := s.store.MoveConversation(ctx, id, projectID, s.cfg.Now()); err != nil {
		return nil, err
	}
	return s.store.GetConversation(ctx, id)
}

func (s *Service) SearchConversations(ctx context.Context, query string, limit int) ([]domain.SearchResult, error) {
	return s.store.SearchConversations(ctx, query, limit)
}

func (s *Service) ListProjects(ctx context.Context) ([]domain.Project, error) {
	return s.store.ListProjects(ctx)
}

// GetRunSnapshot supports reconnect recovery (TAD §14.3).
func (s *Service) GetRunSnapshot(ctx context.Context, runID string) (*domain.RunSnapshot, error) {
	run, err := s.store.GetRun(ctx, runID)
	if err != nil {
		return nil, err
	}
	events, err := s.store.ListRunEvents(ctx, runID)
	if err != nil {
		return nil, err
	}
	var answer strings.Builder
	for _, ev := range events {
		if ev.Type != domain.EventModelTextDelta {
			continue
		}
		var payload domain.TextDeltaPayload
		if json.Unmarshal(ev.Payload, &payload) == nil {
			answer.WriteString(payload.Text)
		}
	}
	s.enrichRun(ctx, run)
	return &domain.RunSnapshot{Run: *run, Events: events, Answer: answer.String()}, nil
}
