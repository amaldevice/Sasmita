// Package desktop is the only place that knows a desktop shell exists.
// MyGo (or the Wails-v3 fallback) implements Bindings; application code never
// imports a shell framework (TAD §18, ADR-001).
package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/artifacts"
	"github.com/amaldevice/sasmita/internal/backup"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/mcp"
	"github.com/amaldevice/sasmita/internal/media"
	"github.com/amaldevice/sasmita/internal/onboarding"
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
	"github.com/amaldevice/sasmita/internal/secrets"
	"github.com/amaldevice/sasmita/internal/skills"
	"github.com/amaldevice/sasmita/internal/usage"
)

type ConversationDTO struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"projectId"`
	Title        string    `json:"title"`
	ActiveModeID string    `json:"activeModeId"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

type ConversationPageDTO struct {
	Items      []ConversationDTO `json:"items"`
	NextCursor string            `json:"nextCursor"`
}

// ProjectDTO exposes only the fields the shell needs. An empty RootURI means
// the project has no folder (and neither do its conversations). Counts feed
// the workspace cards (#178) without extra round trips.
type ProjectDTO struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	RootURI           string    `json:"rootUri"`
	Instructions      string    `json:"instructions"`
	ConversationCount int       `json:"conversationCount"`
	DocumentCount     int       `json:"documentCount"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// ProjectDocumentDTO is one reference document of a project: metadata only,
// never content. Status is indexed, no_text_layer, skipped or error.
type ProjectDocumentDTO struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"projectId"`
	RelPath      string    `json:"relPath"`
	Format       string    `json:"format"`
	Title        string    `json:"title"`
	SizeBytes    int64     `json:"sizeBytes"`
	Status       string    `json:"status"`
	ErrorMessage string    `json:"errorMessage,omitempty"`
	PartCount    int       `json:"partCount"`
	IndexedAt    time.Time `json:"indexedAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

// SearchResultDTO is one full-text search hit; Snippet is a plain-text excerpt.
type SearchResultDTO struct {
	ConversationID string `json:"conversationId"`
	Title          string `json:"title"`
	ProjectID      string `json:"projectId"`
	Snippet        string `json:"snippet"`
}

// UsageDTO is the per-answer figure behind the hover popover. CostEstimated
// and TokenEstimated tell the UI never to present these as provider-reported.
type UsageDTO struct {
	ProviderID       string  `json:"providerId"`
	ModelID          string  `json:"modelId"`
	InputTokens      int64   `json:"inputTokens"`
	OutputTokens     int64   `json:"outputTokens"`
	CacheReadTokens  int64   `json:"cacheReadTokens"`
	CacheWriteTokens int64   `json:"cacheWriteTokens"`
	UncachedTokens   int64   `json:"uncachedTokens"`
	TokenEstimated   bool    `json:"tokenEstimated"`
	HitRate          float64 `json:"hitRate"`
	CostUSD          float64 `json:"costUsd"`
	CostEstimated    bool    `json:"costEstimated"`
	DurationMs       int64   `json:"durationMs"`
	TTFTMs           int64   `json:"ttftMs"`
	GenerationMs     int64   `json:"generationMs"`
}

type MessageDTO struct {
	ID             string `json:"id"`
	ConversationID string `json:"conversationId"`
	Role           string `json:"role"`
	Text           string `json:"text"`
	// Reasoning is the display-only Reasoning Trace for this turn. It comes
	// from the canonical read model, never from active context (ticket #146).
	Reasoning string            `json:"reasoning,omitempty"`
	Blocks    []json.RawMessage `json:"blocks,omitempty"`
	// Media holds image preview descriptors derived from canonical image parts.
	// It never contains image bytes.
	Media     []AttachmentDTO `json:"media,omitempty"`
	CreatedAt time.Time       `json:"createdAt"`
	RunID     string          `json:"runId,omitempty"`
	Usage     *UsageDTO       `json:"usage,omitempty"`
	// Tools carries this Turn's tool calls/results for the timeline (#233),
	// in canonical order, separate from prose and reasoning.
	Tools []ToolPartDTO `json:"tools,omitempty"`
}

// ToolPartDTO is one tool_use/tool_result block of an intermediate Turn.
type ToolPartDTO struct {
	Kind    string          `json:"kind"`
	CallID  string          `json:"callId,omitempty"`
	Name    string          `json:"name,omitempty"`
	Input   json.RawMessage `json:"input,omitempty"`
	Content string          `json:"content,omitempty"`
}

// UsageRowDTO is one per-model or per-day line in Settings › Diagnostics.
type UsageRowDTO struct {
	Key             string  `json:"key"`
	ProviderID      string  `json:"providerId,omitempty"`
	Requests        int64   `json:"requests"`
	InputTokens     int64   `json:"inputTokens"`
	OutputTokens    int64   `json:"outputTokens"`
	CacheReadTokens int64   `json:"cacheReadTokens"`
	HitRate         float64 `json:"hitRate"`
	CostUSD         float64 `json:"costUsd"`
	CostEstimated   bool    `json:"costEstimated"`
}

// UsageDropDTO is the only hit-rate warning the UI is allowed to show.
type UsageDropDTO struct {
	Day  string  `json:"day"`
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

type WebSearchUsageRowDTO struct {
	Key        string `json:"key"`
	ProviderID string `json:"providerId,omitempty"`
	Calls      int64  `json:"calls"`
	Results    int64  `json:"results"`
	Success    int64  `json:"success"`
	Quota      int64  `json:"quota"`
	Cooldown   int64  `json:"cooldown"`
	Budget     int64  `json:"budget"`
	Auth       int64  `json:"auth"`
	Config     int64  `json:"config"`
	Other      int64  `json:"other"`
	Measured   bool   `json:"measured"`
}

type UsageReportDTO struct {
	Models             []UsageRowDTO          `json:"models"`
	Days               []UsageRowDTO          `json:"days"`
	Drop               *UsageDropDTO          `json:"drop,omitempty"`
	WebSearchProviders []WebSearchUsageRowDTO `json:"webSearchProviders"`
	WebSearchDays      []WebSearchUsageRowDTO `json:"webSearchDays"`
}

type ConversationDetailDTO struct {
	Conversation ConversationDTO `json:"conversation"`
	Messages     []MessageDTO    `json:"messages"`
}

type StartRunRequestDTO struct {
	ConversationID string   `json:"conversationId"`
	Text           string   `json:"text"`
	ModelRef       string   `json:"modelRef"`
	ModeID         string   `json:"modeId"`
	ProviderID     string   `json:"providerId,omitempty"`
	Attachments    []string `json:"attachments,omitempty"`
	MediaIDs       []string `json:"mediaIds,omitempty"`
	SkillIDs       []string `json:"skillIds,omitempty"`
}

// RunHandleDTO is a Go-side binding handle. A shell adapter drains Events into
// its own typed channel and exposes the JSON-safe fields to TypeScript.
type RunHandleDTO struct {
	RunID          string
	ConversationID string
	Events         <-chan domain.RunEvent
	Abort          func()
}

// UIDataDTO is the bounded result of a host data fetch. Large UI datasets stay
// in artifacts and never enter the model prompt (TAD §12A.11).
type UIDataDTO struct {
	Ref       string          `json:"ref"`
	Rows      json.RawMessage `json:"rows"`
	Truncated bool            `json:"truncated"`
}

type RunSnapshotDTO struct {
	RunID          string            `json:"runId"`
	ConversationID string            `json:"conversationId"`
	Status         string            `json:"status"`
	Answer         string            `json:"answer"`
	Events         []domain.RunEvent `json:"events"`
	// #232 seam for #233: ACP interrupted runs must not offer Continue.
	ProviderKind string `json:"providerKind,omitempty"`
	Continuable  bool   `json:"continuable"`
}

// RunDTO is the UI-facing lifecycle record used to show interrupted runs and
// their continue hint (TAD §8.3).
type RunDTO struct {
	RunID          string `json:"runId"`
	ConversationID string `json:"conversationId"`
	Status         string `json:"status"`
	Answer         string `json:"answer"`
	OriginalRunID  string `json:"originalRunId,omitempty"`
	// #232 seam for #233 timeline rendering/gating.
	ProviderKind string `json:"providerKind,omitempty"`
	Continuable  bool   `json:"continuable"`
}

// ApprovalDTO is the inline card's data. The exact arguments cross IPC so the
// UI can echo them on resolve; SQLite remains the source of truth for the hash
// recheck. Only plain-language detail is shown on the card.
type ApprovalDTO struct {
	ApprovalID string `json:"approvalId"`
	RunID      string `json:"runId"`
	CallID     string `json:"callId"`
	ToolID     string `json:"toolId"`
	ProjectID  string `json:"projectId,omitempty"`
	Status     string `json:"status"`
	Action     string `json:"action"`
	Resource   string `json:"resource"`
	Impact     string `json:"impact"`
	Message    string `json:"message"`
	Arguments  string `json:"arguments,omitempty"`
	ArgsHash   string `json:"argsHash"`
	PolicyHash string `json:"policyHash"`
	CreatedAt  string `json:"createdAt"`
}

type ArtifactVersionDTO struct {
	Version    int    `json:"version"`
	Ref        string `json:"ref"`
	SHA256     string `json:"sha256"`
	SizeBytes  int    `json:"sizeBytes"`
	SourceKind string `json:"sourceKind"`
}

type ArtifactDTO struct {
	ID             string               `json:"id"`
	Ref            string               `json:"ref"`
	URI            string               `json:"uri"`
	Title          string               `json:"title"`
	SourceKind     string               `json:"sourceKind"`
	RuntimeVersion string               `json:"runtimeVersion"`
	Status         string               `json:"status"`
	Versions       []ArtifactVersionDTO `json:"versions"`
}

// SkillSummaryDTO is one row of the skill catalog: Tier 1 metadata only,
// never the body. AllowedTools rides along so the drawer can warn about
// Mode-incompatible tools without one GetSkill round-trip per visible skill.
// The UI uses it for the "/" autocomplete and chips.
type SkillSummaryDTO struct {
	Name                   string   `json:"name"`
	Description            string   `json:"description"`
	Source                 string   `json:"source"`
	AllowedTools           []string `json:"allowedTools,omitempty"`
	DisableModelInvocation bool     `json:"disableModelInvocation"`
	Internal               bool     `json:"internal"`
}

// SkillDetailDTO is one full skill pack for the drawer (Varian A): metadata
// plus the SKILL.md body. AllowedTools is a UI hint only; policy never reads
// it.
type SkillDetailDTO struct {
	Name                   string   `json:"name"`
	Description            string   `json:"description"`
	Source                 string   `json:"source"`
	Body                   string   `json:"body"`
	Dir                    string   `json:"dir"`
	AllowedTools           []string `json:"allowedTools,omitempty"`
	Tags                   []string `json:"tags,omitempty"`
	Version                string   `json:"version,omitempty"`
	Author                 string   `json:"author,omitempty"`
	DisableModelInvocation bool     `json:"disableModelInvocation"`
	Internal               bool     `json:"internal"`
}

// SkillListDTO is the scan outcome: visible skills plus the untrusted project
// roots the UI prompts for and any load warnings.
type SkillListDTO struct {
	Skills     []SkillSummaryDTO `json:"skills"`
	NeedsTrust []string          `json:"needsTrust,omitempty"`
	Warnings   []string          `json:"warnings,omitempty"`
}

// SkillSettingsDTO mirrors the source switch and the trust gate.
type SkillSettingsDTO struct {
	IncludeGlobalAgents bool     `json:"includeGlobalAgents"`
	TrustedRoots        []string `json:"trustedRoots,omitempty"`
}

// Bindings is the typed IPC surface exposed to the frontend.
type Bindings interface {
	GenerationCommands
	ExportCommands
	CreateConversation(ctx context.Context, projectID, title, modeID string) (ConversationDTO, error)
	ListConversations(ctx context.Context, projectID, cursor string, limit int) (ConversationPageDTO, error)
	ListRecentConversations(ctx context.Context, cursor string, limit int) (ConversationPageDTO, error)
	GetConversation(ctx context.Context, conversationID string) (ConversationDetailDTO, error)
	RenameConversation(ctx context.Context, conversationID, title string) (ConversationDTO, error)
	MoveConversation(ctx context.Context, conversationID, projectID string) (ConversationDTO, error)
	// DeleteConversation is an explicit user action; it removes the conversation
	// and every row and file it owns (ticket #76).
	DeleteConversation(ctx context.Context, conversationID string) error
	SearchConversations(ctx context.Context, query string, limit int) ([]SearchResultDTO, error)
	ListProjects(ctx context.Context) ([]ProjectDTO, error)
	// CreateProject validates the name and returns the stored row.
	CreateProject(ctx context.Context, name string) (ProjectDTO, error)
	// GetProject returns one project including its instructions.
	GetProject(ctx context.Context, projectID string) (ProjectDTO, error)
	// UpdateProject renames a project and replaces its instructions and root URI.
	UpdateProject(ctx context.Context, projectID, name, rootURI, instructions string) (ProjectDTO, error)
	// DeleteProject removes the project; its chats move to Tanpa proyek.
	DeleteProject(ctx context.Context, projectID string) error
	// ImportProjectDocument copies an absolute source path into the managed
	// docs directory and indexes it. The shell owns the file dialog.
	ImportProjectDocument(ctx context.Context, projectID, srcPath string) (ProjectDocumentDTO, error)
	// ListProjectDocuments returns a project's reference documents as metadata.
	ListProjectDocuments(ctx context.Context, projectID string) ([]ProjectDocumentDTO, error)
	// ReindexProjectDocument re-extracts the stored file and replaces its chunks.
	ReindexProjectDocument(ctx context.Context, documentID string) (ProjectDocumentDTO, error)
	// DeleteProjectDocument drops the index rows and the managed file.
	DeleteProjectDocument(ctx context.Context, documentID string) error
	// ImportAttachments imports picked media and returns typed DTOs. Documents
	// keep their path; raw bytes never cross this boundary.
	ImportAttachments(ctx context.Context, conversationID string, paths []string) ([]AttachmentDTO, error)
	// AttachMedia imports a bounded clipboard/drop byte payload through the
	// same media store path as the picker; raw bytes never cross IPC.
	AttachMedia(ctx context.Context, req PasteMediaRequestDTO) ([]AttachmentDTO, error)
	StartRun(ctx context.Context, req StartRunRequestDTO) (RunHandleDTO, error)
	CancelRun(ctx context.Context, runID string) error
	ResumeRun(ctx context.Context, runID string) (RunHandleDTO, error)
	ListRuns(ctx context.Context, conversationID string) ([]RunDTO, error)
	GetRunSnapshot(ctx context.Context, runID string) (RunSnapshotDTO, error)
	ListPendingApprovals(ctx context.Context, conversationID string) ([]ApprovalDTO, error)
	ResolveApproval(ctx context.Context, approvalID, decision, arguments string) (RunHandleDTO, error)
	GetUIData(ctx context.Context, ref string, limit int) (UIDataDTO, error)
	SaveUIState(ctx context.Context, runID, blockID string, patch json.RawMessage) error
	ListArtifacts(ctx context.Context) ([]ArtifactDTO, error)
	OpenArtifact(ctx context.Context, id string) (ArtifactDTO, error)
	// RecoverArtifact is the explicit user Run after a watchdog freeze. The
	// watchdog never calls it: froze_view stays sticky until this command.
	RecoverArtifact(ctx context.Context, id string) error
	AddProviderProfile(ctx context.Context, req AddProviderProfileRequestDTO) (ProviderProfileDTO, error)
	ListProviderProfiles(ctx context.Context) ([]ProviderProfileDTO, error)
	UpdateProviderProfile(ctx context.Context, req UpdateProviderProfileRequestDTO) (ProviderProfileDTO, error)
	DeleteProviderProfile(ctx context.Context, id string) error
	ListModels(ctx context.Context, profileID string) ([]ModelInfoDTO, error)
	TestConnection(ctx context.Context, profileID string) (ConnectionResultDTO, error)
	// ListACPAgentCatalog lists connectable ACP agents with install state.
	ListACPAgentCatalog(ctx context.Context) ([]ACPAgentCatalogDTO, error)
	// LaunchACPTerminal opens the user's terminal on a fixed catalog
	// install/sign-in command for one agent (never a user-supplied command).
	LaunchACPTerminal(ctx context.Context, agentName, action string) error
	ListWebSearchProviders(ctx context.Context) ([]WebSearchProviderDTO, error)
	UpdateWebSearchProvider(ctx context.Context, id string, req UpdateWebSearchProviderRequestDTO) (WebSearchProviderDTO, error)
	SetWebSearchEnabled(ctx context.Context, enabled bool) error
	TestWebSearchProvider(ctx context.Context, id string) (ConnectionResultDTO, error)
	AdoptWebSearchEnv(ctx context.Context, id string) (WebSearchProviderDTO, error)
	DetectSearXNG(ctx context.Context) (bool, error)
	ListExamplePrompts(ctx context.Context) []ExamplePromptDTO
	DetectLocalEndpoints(ctx context.Context) ([]LocalEndpointDTO, error)
	GetUsageReport(ctx context.Context) (UsageReportDTO, error)
	// GetBugReport composes the safe diagnostics payload for the in-app bug
	// report dialog (#176): aggregates only, never secrets or content.
	GetBugReport(ctx context.Context) (BugReportDTO, error)
	ListModes(ctx context.Context) []ModeDTO
	EstimateSwitch(ctx context.Context, req SwitchEstimateRequestDTO) (SwitchEstimateDTO, error)
	// User Mode commands. Built-ins stay read-only in the Go catalog.
	CreateUserMode(ctx context.Context, req ModeInputDTO) (ModeDTO, error)
	UpdateUserMode(ctx context.Context, id string, req ModeInputDTO) (ModeDTO, error)
	DuplicateUserMode(ctx context.Context, id string) (ModeDTO, error)
	DeleteUserMode(ctx context.Context, id string) error
	CompactConversation(ctx context.Context, conversationID string) (CompactionDTO, error)
	ListMCPServers(ctx context.Context) ([]MCPServerViewDTO, error)
	AddMCPServer(ctx context.Context, req AddMCPServerRequestDTO) (MCPServerViewDTO, error)
	TestMCPServer(ctx context.Context, id string) (MCPTestResultDTO, error)
	EnableMCPServer(ctx context.Context, id string) error
	DisableMCPServer(ctx context.Context, id string) error
	RemoveMCPServer(ctx context.Context, id string) error
	// Data commands back Settings › Data. The shell owns the file dialogs and
	// passes only an absolute archive path across this boundary.
	GetDataUsage(ctx context.Context) (DataUsageDTO, error)
	BackupData(ctx context.Context, path string) (BackupResultDTO, error)
	RestoreData(ctx context.Context, path string) (RestoreResultDTO, error)
	// Skill commands back the "/" picker, chips, drawer and settings (#179).
	// ListSkills scans user and trusted project trees; untrusted roots
	// surface in NeedsTrust for the trust prompt.
	ListSkills(ctx context.Context) (SkillListDTO, error)
	// GetSkill returns one full pack including the SKILL.md body.
	GetSkill(ctx context.Context, name string) (SkillDetailDTO, error)
	// SaveSkill creates or replaces ~/.sasmita/skills/<name>/SKILL.md.
	SaveSkill(ctx context.Context, name, content string) (SkillDetailDTO, error)
	// DeleteSkill removes a ~/.sasmita/skills pack; project trees are never
	// deleted from here.
	DeleteSkill(ctx context.Context, name string) error
	// GetSkillSettings returns the global .agents toggle and trust set.
	GetSkillSettings(ctx context.Context) (SkillSettingsDTO, error)
	// SetSkillsIncludeGlobalAgents flips scanning of ~/.agents/skills.
	SetSkillsIncludeGlobalAgents(ctx context.Context, include bool) error
	// TrustSkillRoot approves one absolute project folder for scanning.
	TrustSkillRoot(ctx context.Context, root string) error
	// UntrustSkillRoot drops a folder from the trust set.
	UntrustSkillRoot(ctx context.Context, root string) error
}

// Service adapts the application service to the typed bindings. It is shared
// by every shell implementation.
type Service struct {
	svc              *appsvc.Service
	providers        *appsvc.ProviderService
	mcp              *mcp.Manager
	localProbe       onboarding.Probe
	uiDataDir        string
	media            *media.Service
	backup           *backup.Service
	webSearch        *appsvc.WebSearchService
	webSearchStore   *repositories.Store
	webSearchSecrets secrets.Store
}

// SetUIDataDir configures the read-only artifact directory used by the bounded
// UI data API. It does not change any existing binding signature.
func (s *Service) SetUIDataDir(dir string) { s.uiDataDir = dir }

var _ Bindings = (*Service)(nil)

func NewService(svc *appsvc.Service) *Service {
	return &Service{svc: svc}
}

// NewServiceWithProviders wires the provider-profile commands in addition to
// the chat commands. NewService remains available for chat-only shells.
func NewServiceWithProviders(svc *appsvc.Service, providers *appsvc.ProviderService) *Service {
	return &Service{svc: svc, providers: providers}
}

func (s *Service) CreateConversation(ctx context.Context, projectID, title, modeID string) (ConversationDTO, error) {
	conv, err := s.svc.CreateConversation(ctx, projectID, title, modeID)
	if err != nil {
		return ConversationDTO{}, err
	}
	return conversationDTO(*conv), nil
}

func (s *Service) ListConversations(ctx context.Context, projectID, cursor string, limit int) (ConversationPageDTO, error) {
	convs, next, err := s.svc.ListConversations(ctx, projectID, cursor, limit)
	if err != nil {
		return ConversationPageDTO{}, err
	}
	items := make([]ConversationDTO, 0, len(convs))
	for _, conv := range convs {
		items = append(items, conversationDTO(conv))
	}
	return ConversationPageDTO{Items: items, NextCursor: next}, nil
}

func (s *Service) ListRecentConversations(ctx context.Context, cursor string, limit int) (ConversationPageDTO, error) {
	convs, next, err := s.svc.ListRecentConversations(ctx, cursor, limit)
	if err != nil {
		return ConversationPageDTO{}, err
	}
	items := make([]ConversationDTO, 0, len(convs))
	for _, conv := range convs {
		items = append(items, conversationDTO(conv))
	}
	return ConversationPageDTO{Items: items, NextCursor: next}, nil
}

// toolPartDTO projects one raw tool block for the #233 timeline. Non-tool
// blocks report false so the caller can still surface their thinking text.
func toolPartDTO(raw json.RawMessage) (ToolPartDTO, bool) {
	var probe struct {
		Type      string          `json:"type"`
		ID        string          `json:"id"`
		Name      string          `json:"name"`
		Input     json.RawMessage `json:"input"`
		ToolUseID string          `json:"tool_use_id"`
		Content   json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &probe) != nil {
		return ToolPartDTO{}, false
	}
	switch probe.Type {
	case "tool_use":
		return ToolPartDTO{Kind: "tool_use", CallID: probe.ID, Name: probe.Name, Input: probe.Input}, true
	case "tool_result":
		content := string(probe.Content)
		var text string
		if json.Unmarshal(probe.Content, &text) == nil {
			content = text
		}
		return ToolPartDTO{Kind: "tool_result", CallID: probe.ToolUseID, Content: content}, true
	}
	return ToolPartDTO{}, false
}

func (s *Service) GetConversation(ctx context.Context, conversationID string) (ConversationDetailDTO, error) {
	detail, err := s.svc.GetConversation(ctx, conversationID)
	if err != nil {
		return ConversationDetailDTO{}, err
	}
	messages := make([]MessageDTO, 0, len(detail.Messages))
	for _, m := range detail.Messages {
		var blocks []json.RawMessage
		var mediaDTOs []AttachmentDTO
		var reasoning, text strings.Builder
		var tools []ToolPartDTO
		for _, part := range m.Content {
			if part.Type == domain.PartReasoning {
				reasoning.WriteString(part.Text)
			}
			if part.Type == "text" {
				if part.Text != "" {
					text.WriteString(part.Text)
				} else if len(part.Raw) > 0 {
					var probe struct {
						Text string `json:"text"`
					}
					if json.Unmarshal(part.Raw, &probe) == nil {
						text.WriteString(probe.Text)
					}
				}
			}
			if len(part.Raw) > 0 {
				if tool, ok := toolPartDTO(part.Raw); ok {
					tools = append(tools, tool)
				} else {
					var probe struct {
						Thinking string `json:"thinking"`
					}
					if json.Unmarshal(part.Raw, &probe) == nil && probe.Thinking != "" {
						reasoning.WriteString(probe.Thinking)
					}
				}
			}
			if part.Type == "ui_block" && len(part.Raw) > 0 {
				blocks = append(blocks, append(json.RawMessage(nil), part.Raw...))
			}
			if domain.IsMedia(part) && (part.Type == "image" || part.Type == "audio" || part.Type == "video") {
				mediaDTOs = append(mediaDTOs, AttachmentDTO{
					ID: part.MediaID, Kind: part.Type, MIME: part.MIME, Name: part.Name,
					Size: part.Size, Width: part.Width, Height: part.Height,
					DurationSeconds: part.DurationSeconds,
					PreviewURL:      "media://" + part.MediaID,
				})
			}
		}
		messages = append(messages, MessageDTO{
			ID: m.ID, ConversationID: m.ConversationID, Role: string(m.Role),
			Text: text.String(), Reasoning: reasoning.String(), Blocks: blocks, Media: mediaDTOs,
			CreatedAt: m.CreatedAt, RunID: m.RunID, Usage: usageDTO(m.Usage), Tools: tools,
		})
	}
	return ConversationDetailDTO{Conversation: conversationDTO(detail.Conversation), Messages: messages}, nil
}

func (s *Service) RenameConversation(ctx context.Context, conversationID, title string) (ConversationDTO, error) {
	conv, err := s.svc.RenameConversation(ctx, conversationID, title)
	if err != nil {
		return ConversationDTO{}, err
	}
	return conversationDTO(*conv), nil
}

func (s *Service) MoveConversation(ctx context.Context, conversationID, projectID string) (ConversationDTO, error) {
	conv, err := s.svc.MoveConversation(ctx, conversationID, projectID)
	if err != nil {
		return ConversationDTO{}, err
	}
	return conversationDTO(*conv), nil
}

func (s *Service) DeleteConversation(ctx context.Context, conversationID string) error {
	return s.svc.DeleteConversation(ctx, conversationID)
}

func (s *Service) SearchConversations(ctx context.Context, query string, limit int) ([]SearchResultDTO, error) {
	hits, err := s.svc.SearchConversations(ctx, query, limit)
	if err != nil {
		return nil, err
	}
	out := make([]SearchResultDTO, 0, len(hits))
	for _, h := range hits {
		out = append(out, SearchResultDTO{
			ConversationID: h.ConversationID, Title: h.Title,
			ProjectID: h.ProjectID, Snippet: h.Snippet,
		})
	}
	return out, nil
}

func (s *Service) ListProjects(ctx context.Context) ([]ProjectDTO, error) {
	projects, err := s.svc.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectDTO, 0, len(projects))
	for _, p := range projects {
		dto := ProjectDTO{
			ID: p.ID, Name: p.Name, RootURI: p.RootURI, Instructions: p.Instructions,
			CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
		}
		// Counts degrade to zero: a card must render even when a count query
		// fails, exactly like the bug-report aggregates (#176).
		dto.ConversationCount, _ = s.svc.ProjectConversationCount(ctx, p.ID)
		dto.DocumentCount, _ = s.svc.ProjectDocumentCount(ctx, p.ID)
		out = append(out, dto)
	}
	return out, nil
}

// CreateProject validates the name in appsvc and returns the stored row.
func (s *Service) CreateProject(ctx context.Context, name string) (ProjectDTO, error) {
	p, err := s.svc.CreateProject(ctx, name)
	if err != nil {
		return ProjectDTO{}, err
	}
	return s.projectDTO(ctx, *p)
}

// GetProject returns one project including its instructions for the editor.
func (s *Service) GetProject(ctx context.Context, projectID string) (ProjectDTO, error) {
	p, err := s.svc.GetProject(ctx, projectID)
	if err != nil {
		return ProjectDTO{}, err
	}
	return s.projectDTO(ctx, *p)
}

// UpdateProject renames a project and replaces its instructions and root URI.
func (s *Service) UpdateProject(ctx context.Context, projectID, name, rootURI, instructions string) (ProjectDTO, error) {
	p, err := s.svc.UpdateProject(ctx, projectID, name, rootURI, instructions)
	if err != nil {
		return ProjectDTO{}, err
	}
	return s.projectDTO(ctx, *p)
}

// DeleteProject removes the project while its chats move to Tanpa proyek.
// The managed docs directory is dropped by appsvc after the commit.
func (s *Service) DeleteProject(ctx context.Context, projectID string) error {
	return s.svc.DeleteProject(ctx, projectID)
}

func (s *Service) projectDTO(ctx context.Context, p domain.Project) (ProjectDTO, error) {
	dto := ProjectDTO{
		ID: p.ID, Name: p.Name, RootURI: p.RootURI, Instructions: p.Instructions,
		CreatedAt: p.CreatedAt, UpdatedAt: p.UpdatedAt,
	}
	dto.ConversationCount, _ = s.svc.ProjectConversationCount(ctx, p.ID)
	dto.DocumentCount, _ = s.svc.ProjectDocumentCount(ctx, p.ID)
	return dto, nil
}

// ImportProjectDocument copies an absolute source path into the managed docs
// directory and indexes it. The shell owns the file dialog.
func (s *Service) ImportProjectDocument(ctx context.Context, projectID, srcPath string) (ProjectDocumentDTO, error) {
	doc, err := s.svc.ImportProjectDocument(ctx, projectID, srcPath)
	if err != nil {
		return ProjectDocumentDTO{}, err
	}
	return projectDocumentDTO(doc), nil
}

// ListProjectDocuments returns a project's reference documents as metadata.
func (s *Service) ListProjectDocuments(ctx context.Context, projectID string) ([]ProjectDocumentDTO, error) {
	docs, err := s.svc.ListProjectDocuments(ctx, projectID)
	if err != nil {
		return nil, err
	}
	out := make([]ProjectDocumentDTO, 0, len(docs))
	for _, d := range docs {
		out = append(out, projectDocumentDTO(d))
	}
	return out, nil
}

// ReindexProjectDocument re-extracts the stored file and replaces its chunks.
// On extraction failure appsvc still returns the errored row for the badge.
func (s *Service) ReindexProjectDocument(ctx context.Context, documentID string) (ProjectDocumentDTO, error) {
	doc, err := s.svc.ReindexProjectDocument(ctx, documentID)
	if err != nil {
		return projectDocumentDTO(doc), err
	}
	return projectDocumentDTO(doc), nil
}

// DeleteProjectDocument drops the index rows and the managed file.
func (s *Service) DeleteProjectDocument(ctx context.Context, documentID string) error {
	return s.svc.DeleteProjectDocument(ctx, documentID)
}

// ListSkills scans the user trees and trusted project trees for the "/"
// picker and settings. Summaries carry no body; the drawer loads one pack
// through GetSkill.
func (s *Service) ListSkills(ctx context.Context) (SkillListDTO, error) {
	report, err := s.svc.ListSkills(ctx)
	if err != nil {
		return SkillListDTO{}, err
	}
	out := SkillListDTO{
		Skills:     make([]SkillSummaryDTO, 0, len(report.Skills)),
		NeedsTrust: append([]string(nil), report.NeedsTrust...),
		Warnings:   append([]string(nil), report.LoadWarnings...),
	}
	for _, e := range report.Skills {
		out.Skills = append(out.Skills, SkillSummaryDTO{
			Name: e.Name, Description: e.Description, Source: string(e.Source),
			AllowedTools:           append([]string(nil), e.AllowedTools...),
			DisableModelInvocation: e.DisableModelInvocation, Internal: e.Internal,
		})
	}
	sortSkillSummaries(out.Skills)
	return out, nil
}

// GetSkill returns one full pack including the SKILL.md body for the drawer.
func (s *Service) GetSkill(ctx context.Context, name string) (SkillDetailDTO, error) {
	entry, err := s.svc.GetSkill(ctx, name)
	if err != nil {
		return SkillDetailDTO{}, err
	}
	return skillDetailDTO(entry), nil
}

// SaveSkill creates or replaces a user-level pack and returns it.
func (s *Service) SaveSkill(ctx context.Context, name, content string) (SkillDetailDTO, error) {
	saved, err := s.svc.SaveSkill(ctx, name, content)
	if err != nil {
		return SkillDetailDTO{}, err
	}
	entry, err := s.svc.GetSkill(ctx, saved.Name)
	if err != nil {
		return SkillDetailDTO{}, err
	}
	return skillDetailDTO(entry), nil
}

// DeleteSkill removes a user-level pack.
func (s *Service) DeleteSkill(ctx context.Context, name string) error {
	return s.svc.DeleteSkill(ctx, name)
}

// GetSkillSettings returns the source toggle and the trusted roots.
func (s *Service) GetSkillSettings(ctx context.Context) (SkillSettingsDTO, error) {
	settings, err := s.svc.GetSkillSettings(ctx)
	if err != nil {
		return SkillSettingsDTO{}, err
	}
	return SkillSettingsDTO{
		IncludeGlobalAgents: settings.IncludeGlobalAgents,
		TrustedRoots:        append([]string(nil), settings.TrustedRoots...),
	}, nil
}

// SetSkillsIncludeGlobalAgents flips scanning of the shared ~/.agents tree.
func (s *Service) SetSkillsIncludeGlobalAgents(ctx context.Context, include bool) error {
	return s.svc.SetSkillsIncludeGlobalAgents(ctx, include)
}

// TrustSkillRoot approves one absolute project folder for skill scanning.
func (s *Service) TrustSkillRoot(ctx context.Context, root string) error {
	return s.svc.TrustSkillRoot(ctx, root)
}

// UntrustSkillRoot drops a project folder from the trust set.
func (s *Service) UntrustSkillRoot(ctx context.Context, root string) error {
	return s.svc.UntrustSkillRoot(ctx, root)
}

func skillDetailDTO(e skills.Entry) SkillDetailDTO {
	return SkillDetailDTO{
		Name: e.Name, Description: e.Description, Source: string(e.Source),
		Body: e.Body, Dir: e.Dir,
		AllowedTools: append([]string(nil), e.AllowedTools...),
		Tags:         append([]string(nil), e.Tags...),
		Version:      e.Version, Author: e.Author,
		DisableModelInvocation: e.DisableModelInvocation, Internal: e.Internal,
	}
}

func sortSkillSummaries(in []SkillSummaryDTO) {
	for i := 1; i < len(in); i++ {
		for j := i; j > 0 && in[j].Name < in[j-1].Name; j-- {
			in[j], in[j-1] = in[j-1], in[j]
		}
	}
}

func projectDocumentDTO(d repositories.ProjectDocument) ProjectDocumentDTO {
	return ProjectDocumentDTO{
		ID: d.ID, ProjectID: d.ProjectID, RelPath: d.RelPath, Format: d.Format,
		Title: d.Title, SizeBytes: d.SizeBytes, Status: d.Status,
		ErrorMessage: d.ErrorMessage, PartCount: d.PartCount,
		IndexedAt: d.IndexedAt, UpdatedAt: d.UpdatedAt,
	}
}

func (s *Service) StartRun(ctx context.Context, req StartRunRequestDTO) (RunHandleDTO, error) {
	handle, err := s.svc.StartRun(ctx, domain.StartRunRequest{
		ConversationID: req.ConversationID,
		Text:           req.Text,
		ModelRef:       req.ModelRef,
		ModeID:         req.ModeID,
		ProviderID:     req.ProviderID,
		Attachments:    req.Attachments,
		MediaIDs:       req.MediaIDs,
		SkillIDs:       req.SkillIDs,
	})
	if err != nil {
		return RunHandleDTO{}, err
	}
	return RunHandleDTO{
		RunID:          handle.RunID,
		ConversationID: handle.ConversationID,
		Events:         handle.Events(),
		Abort:          handle.Abort,
	}, nil
}

func (s *Service) CancelRun(ctx context.Context, runID string) error {
	return s.svc.CancelRun(ctx, runID)
}

func (s *Service) ResumeRun(ctx context.Context, runID string) (RunHandleDTO, error) {
	handle, err := s.svc.ResumeRun(ctx, runID)
	if err != nil {
		return RunHandleDTO{}, err
	}
	return RunHandleDTO{
		RunID:          handle.RunID,
		ConversationID: handle.ConversationID,
		Events:         handle.Events(),
	}, nil
}

func (s *Service) ListRuns(ctx context.Context, conversationID string) ([]RunDTO, error) {
	runs, err := s.svc.ListRuns(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	out := make([]RunDTO, 0, len(runs))
	for _, run := range runs {
		out = append(out, RunDTO{
			RunID: run.ID, ConversationID: run.ConversationID, Status: string(run.Status),
			OriginalRunID: run.OriginalRunID,
			ProviderKind:  run.ProviderKind, Continuable: run.Continuable,
		})
	}
	return out, nil
}

func (s *Service) GetRunSnapshot(ctx context.Context, runID string) (RunSnapshotDTO, error) {
	snapshot, err := s.svc.GetRunSnapshot(ctx, runID)
	if err != nil {
		return RunSnapshotDTO{}, err
	}
	return RunSnapshotDTO{
		RunID:          snapshot.Run.ID,
		ConversationID: snapshot.Run.ConversationID,
		Status:         string(snapshot.Run.Status),
		Answer:         snapshot.Answer,
		Events:         snapshot.Events,
		ProviderKind:   snapshot.Run.ProviderKind,
		Continuable:    snapshot.Run.Continuable,
	}, nil
}

func (s *Service) ListPendingApprovals(ctx context.Context, conversationID string) ([]ApprovalDTO, error) {
	approvals, err := s.svc.PendingApprovals(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	out := make([]ApprovalDTO, 0, len(approvals))
	for _, a := range approvals {
		out = append(out, approvalDTO(a))
	}
	return out, nil
}

const (
	maxUIDataRows  = 2000
	maxUIDataBytes = 5 << 20
)

var uiArtifactRef = regexp.MustCompile(`^artifact://([A-Za-z0-9_-]{1,128})$`)

// GetUIData resolves an opaque artifact reference to a bounded slice of rows.
// The ref never becomes a filesystem path supplied by the model: only a safe
// id is joined to the configured directory, and both file size and row count
// are capped.
func (s *Service) GetUIData(_ context.Context, ref string, limit int) (UIDataDTO, error) {
	m := uiArtifactRef.FindStringSubmatch(ref)
	if m == nil || s.uiDataDir == "" {
		return UIDataDTO{}, domain.ErrInvalidArgument
	}
	path := filepath.Join(s.uiDataDir, m[1]+".json")
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxUIDataBytes {
		return UIDataDTO{}, domain.ErrNotFound
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return UIDataDTO{}, err
	}
	var rows []json.RawMessage
	if err := json.Unmarshal(raw, &rows); err != nil {
		return UIDataDTO{}, fmt.Errorf("invalid UI data: %w", err)
	}
	if limit <= 0 || limit > maxUIDataRows {
		limit = maxUIDataRows
	}
	truncated := len(rows) > limit
	if truncated {
		rows = rows[:limit]
	}
	encoded, err := json.Marshal(rows)
	if err != nil {
		return UIDataDTO{}, err
	}
	return UIDataDTO{Ref: ref, Rows: encoded, Truncated: truncated}, nil
}

func (s *Service) SaveUIState(ctx context.Context, runID, blockID string, patch json.RawMessage) error {
	return s.svc.SaveUIState(ctx, runID, blockID, patch)
}

// ListArtifacts returns every persisted Tier 2 artifact with immutable version metadata.
func (s *Service) ListArtifacts(ctx context.Context) ([]ArtifactDTO, error) {
	items, err := s.svc.ListArtifacts(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ArtifactDTO, 0, len(items))
	for _, a := range items {
		out = append(out, artifactDTO(a))
	}
	return out, nil
}

// OpenArtifact loads one Tier 2 artifact by ID.
func (s *Service) OpenArtifact(ctx context.Context, id string) (ArtifactDTO, error) {
	a, err := s.svc.OpenArtifact(ctx, id)
	if err != nil {
		return ArtifactDTO{}, err
	}
	return artifactDTO(*a), nil
}

func artifactDTO(a artifacts.Artifact) ArtifactDTO {
	versions := make([]ArtifactVersionDTO, 0, len(a.Versions))
	for _, v := range a.Versions {
		versions = append(versions, ArtifactVersionDTO{
			Version:    v.Number,
			Ref:        v.Ref,
			SHA256:     v.SHA256,
			SizeBytes:  v.Size,
			SourceKind: string(v.Kind),
		})
	}
	return ArtifactDTO{
		ID:             a.ID,
		Ref:            a.Ref,
		URI:            a.URI,
		Title:          a.DisplayTitle(),
		SourceKind:     string(a.SourceKind),
		RuntimeVersion: a.RuntimeVersion,
		Status:         string(a.Status),
		Versions:       versions,
	}
}

// RecoverArtifact delegates the user-driven edge out of froze_view to the
// application service; no version bytes are rewritten on this path.
func (s *Service) RecoverArtifact(ctx context.Context, id string) error {
	return s.svc.RecoverArtifact(ctx, id)
}

// GetUsageReport exposes the Diagnostics aggregation; the hit-rate warning is
// carried here and is not part of any chat read model.
func (s *Service) GetUsageReport(ctx context.Context) (UsageReportDTO, error) {
	report, err := s.svc.GetUsageReport(ctx)
	if err != nil {
		return UsageReportDTO{}, err
	}
	out := UsageReportDTO{
		Models:             make([]UsageRowDTO, 0, len(report.Models)),
		Days:               make([]UsageRowDTO, 0, len(report.Days)),
		WebSearchProviders: make([]WebSearchUsageRowDTO, 0, len(report.WebSearchProviders)),
		WebSearchDays:      make([]WebSearchUsageRowDTO, 0, len(report.WebSearchDays)),
	}
	for _, row := range report.Models {
		out.Models = append(out.Models, usageRowDTO(row))
	}
	for _, row := range report.Days {
		out.Days = append(out.Days, usageRowDTO(row))
	}
	for _, row := range report.WebSearchProviders {
		out.WebSearchProviders = append(out.WebSearchProviders, webSearchUsageRowDTO(row))
	}
	for _, row := range report.WebSearchDays {
		out.WebSearchDays = append(out.WebSearchDays, webSearchUsageRowDTO(row))
	}
	if report.Drop != nil {
		out.Drop = &UsageDropDTO{Day: report.Drop.Day, From: report.Drop.From, To: report.Drop.To}
	}
	return out, nil
}

// ResolveApproval records the decision and, when the approval belongs to an
// interrupted run with no live waiter, auto-resumes the root run (#230). The
// returned handle is the new attempt's stream; an empty RunID means a live
// run was woken on its existing stream instead.
func (s *Service) ResolveApproval(ctx context.Context, approvalID, decision, arguments string) (RunHandleDTO, error) {
	var raw json.RawMessage
	if arguments != "" {
		raw = json.RawMessage(arguments)
	}
	handle, err := s.svc.ResolveApproval(ctx, approvalID, decision, raw)
	if err != nil || handle == nil {
		return RunHandleDTO{}, err
	}
	return RunHandleDTO{
		RunID:          handle.RunID,
		ConversationID: handle.ConversationID,
		Events:         handle.Events(),
		Abort:          handle.Abort,
	}, nil
}

func approvalDTO(a domain.Approval) ApprovalDTO {
	return ApprovalDTO{
		ApprovalID: a.ID, RunID: a.RunID, CallID: a.CallID, ToolID: a.ToolID, ProjectID: a.ProjectID,
		Status: a.Status, Action: a.Action, Resource: a.Resource, Impact: a.Impact,
		Message: a.Message, Arguments: string(a.Arguments),
		ArgsHash: a.ArgsHash, PolicyHash: a.PolicyHash,
		CreatedAt: a.CreatedAt.UTC().Format(time.RFC3339Nano),
	}
}

func webSearchUsageRowDTO(row usage.WebSearchRow) WebSearchUsageRowDTO {
	return WebSearchUsageRowDTO{
		Key: row.Key, ProviderID: row.ProviderID, Calls: row.Calls, Results: row.Results,
		Success: row.Success, Quota: row.Quota, Cooldown: row.Cooldown,
		Budget: row.Budget, Auth: row.Auth, Config: row.Config, Other: row.Other, Measured: row.Measured,
	}
}

func usageRowDTO(row usage.Row) UsageRowDTO {
	return UsageRowDTO{
		Key: row.Key, ProviderID: row.ProviderID, Requests: row.Requests,
		InputTokens: row.InputTokens, OutputTokens: row.OutputTokens,
		CacheReadTokens: row.CacheReadTokens, HitRate: row.HitRate,
		CostUSD: row.CostUSD, CostEstimated: row.CostEstimated,
	}
}

func usageDTO(u *usage.AnswerUsage) *UsageDTO {
	if u == nil {
		return nil
	}
	return &UsageDTO{
		ProviderID: u.ProviderID, ModelID: u.ModelID,
		InputTokens: u.InputTokens, OutputTokens: u.OutputTokens,
		CacheReadTokens: u.CacheReadTokens, CacheWriteTokens: u.CacheWriteTokens,
		UncachedTokens: u.UncachedTokens, TokenEstimated: u.TokenEstimated,
		HitRate: u.HitRate, CostUSD: u.CostUSD,
		CostEstimated: u.CostEstimated, DurationMs: u.DurationMs,
		TTFTMs: u.TTFTMs, GenerationMs: u.GenerationMs,
	}
}

func conversationDTO(c domain.Conversation) ConversationDTO {
	return ConversationDTO{
		ID: c.ID, ProjectID: c.ProjectID, Title: c.Title,
		ActiveModeID: c.ActiveModeID, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
	}
}
