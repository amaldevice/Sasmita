package desktop

import (
	"context"

	"github.com/amaldevice/sasmita/internal/appsvc"
	"github.com/amaldevice/sasmita/internal/domain"
)

// The DTOs below are the JSON-safe report surface. Every field is an opaque ID,
// plain text or number: no provider bytes or file paths cross this boundary.

type OutlineItemDTO struct {
	ID           string `json:"id"`
	Title        string `json:"title"`
	Requirements string `json:"requirements,omitempty"`
}

type ReportSectionDTO struct {
	ID           string `json:"id"`
	TaskID       string `json:"taskId"`
	OutlineID    string `json:"outlineId"`
	Position     int    `json:"position"`
	Title        string `json:"title"`
	Requirements string `json:"requirements"`
	State        string `json:"state"`
	Content      string `json:"content"`
	ArtifactID   string `json:"artifactId,omitempty"`
	Version      int    `json:"version"`
	// Revision is the section's own concurrency counter (#276). Edits and
	// approvals echo back the revision they read; the service rejects a
	// stale revision with domain.ErrSectionConflict.
	Revision int `json:"revision"`
}

type GenerationTaskDTO struct {
	ID                string             `json:"id"`
	ConversationID    string             `json:"conversationId,omitempty"`
	ProjectID         string             `json:"projectId,omitempty"`
	Title             string             `json:"title"`
	ModelRef          string             `json:"modelRef"`
	ProviderID        string             `json:"providerId,omitempty"`
	ModeID            string             `json:"modeId,omitempty"`
	Status            string             `json:"status"`
	Outline           []OutlineItemDTO   `json:"outline"`
	OutlineApproved   bool               `json:"outlineApproved"`
	Sections          []ReportSectionDTO `json:"sections"`
	BudgetTokens      int64              `json:"budgetTokens"`
	UsedTokens        int64              `json:"usedTokens"`
	ContinuitySummary string             `json:"continuitySummary,omitempty"`
	References        []string           `json:"references,omitempty"`
	ArtifactIDs       []string           `json:"artifactIds,omitempty"`
	CurrentRunID      string             `json:"currentRunId,omitempty"`
}

type StartGenerationRequestDTO struct {
	ConversationID string           `json:"conversationId,omitempty"`
	ProjectID      string           `json:"projectId,omitempty"`
	Title          string           `json:"title"`
	Prompt         string           `json:"prompt,omitempty"`
	Outline        []OutlineItemDTO `json:"outline,omitempty"`
	BudgetTokens   int64            `json:"budgetTokens"`
	ModelRef       string           `json:"modelRef,omitempty"`
	ModeID         string           `json:"modeId,omitempty"`
	ProviderID     string           `json:"providerId,omitempty"`
}

// Editing and export inputs for #87. Every field is an opaque ID or plain
// text; no provider bytes or file paths cross the desktop boundary. Revision
// is the section's own concurrency counter (#276): the renderer echoes back
// the revision it read so a stale edit is rejected with ErrSectionConflict.
type RewriteSelectionRequestDTO struct {
	TaskID    string `json:"taskId"`
	SectionID string `json:"sectionId"`
	Old       string `json:"old"`
	New       string `json:"new"`
	Revision  int    `json:"revision"`
}

type ContinueSectionRequestDTO struct {
	TaskID      string `json:"taskId"`
	SectionID   string `json:"sectionId"`
	Instruction string `json:"instruction,omitempty"`
	Revision    int    `json:"revision"`
}

type ReportExportDTO struct {
	ArtifactID string `json:"artifactId"`
	Ref        string `json:"ref"`
	URI        string `json:"uri"`
	Version    int    `json:"version"`
	SHA256     string `json:"sha256,omitempty"`
}

// GenerationHandleDTO mirrors RunHandleDTO: a shell adapter drains Events into
// its own channel and exposes only JSON-safe fields to the frontend.
type GenerationHandleDTO struct {
	TaskID string
	RunID  string
	Events <-chan domain.RunEvent
	Abort  func()
}

// GenerationCommands is the long-form slice of Bindings. Keeping it in its own
// interface lets the shell register just these commands in a separate file.
type GenerationCommands interface {
	StartGeneration(ctx context.Context, req StartGenerationRequestDTO) (GenerationHandleDTO, error)
	ApproveOutline(ctx context.Context, taskID string) (GenerationHandleDTO, error)
	PauseGeneration(ctx context.Context, taskID string) error
	ResumeGeneration(ctx context.Context, taskID string) (GenerationHandleDTO, error)
	CancelGeneration(ctx context.Context, taskID string) error
	GetGenerationTask(ctx context.Context, taskID string) (GenerationTaskDTO, error)
	ListGenerationTasks(ctx context.Context, conversationID string) ([]GenerationTaskDTO, error)
	ApproveSection(ctx context.Context, taskID, sectionID string, revision int) (ReportSectionDTO, error)
	RegenerateSection(ctx context.Context, taskID, sectionID string, revision int) (ReportSectionDTO, error)
	RewriteSelection(ctx context.Context, req RewriteSelectionRequestDTO) (ReportSectionDTO, error)
	ContinueSection(ctx context.Context, req ContinueSectionRequestDTO) (ReportSectionDTO, error)
	ExportReport(ctx context.Context, taskID string) (ReportExportDTO, error)
	ListAllGenerationTasks(ctx context.Context) ([]GenerationTaskDTO, error)
	DeleteGenerationTask(ctx context.Context, taskID string) error
	ExtendBudget(ctx context.Context, taskID string, additionalTokens int64) (GenerationTaskDTO, error)
}

var _ GenerationCommands = (*Service)(nil)

func (s *Service) StartGeneration(ctx context.Context, req StartGenerationRequestDTO) (GenerationHandleDTO, error) {
	outline := make([]domain.OutlineItem, 0, len(req.Outline))
	for _, item := range req.Outline {
		outline = append(outline, domain.OutlineItem{ID: item.ID, Title: item.Title, Requirements: item.Requirements})
	}
	handle, err := s.svc.StartGeneration(ctx, domain.StartGenerationRequest{
		ConversationID: req.ConversationID, ProjectID: req.ProjectID, Title: req.Title, Prompt: req.Prompt,
		Outline: outline, BudgetTokens: req.BudgetTokens, ModelRef: req.ModelRef,
		ModeID: req.ModeID, ProviderID: req.ProviderID,
	})
	if err != nil {
		return GenerationHandleDTO{}, err
	}
	return generationHandleDTO(handle), nil
}

func (s *Service) ApproveOutline(ctx context.Context, taskID string) (GenerationHandleDTO, error) {
	handle, err := s.svc.ApproveOutline(ctx, taskID)
	if err != nil {
		return GenerationHandleDTO{}, err
	}
	return generationHandleDTO(handle), nil
}

func (s *Service) PauseGeneration(ctx context.Context, taskID string) error {
	return s.svc.PauseGeneration(ctx, taskID)
}

func (s *Service) ResumeGeneration(ctx context.Context, taskID string) (GenerationHandleDTO, error) {
	handle, err := s.svc.ResumeGeneration(ctx, taskID)
	if err != nil {
		return GenerationHandleDTO{}, err
	}
	return generationHandleDTO(handle), nil
}

func (s *Service) CancelGeneration(ctx context.Context, taskID string) error {
	return s.svc.CancelGeneration(ctx, taskID)
}

func (s *Service) GetGenerationTask(ctx context.Context, taskID string) (GenerationTaskDTO, error) {
	task, err := s.svc.GetGenerationTask(ctx, taskID)
	if err != nil {
		return GenerationTaskDTO{}, err
	}
	return generationTaskDTO(*task), nil
}

func (s *Service) ListGenerationTasks(ctx context.Context, conversationID string) ([]GenerationTaskDTO, error) {
	tasks, err := s.svc.ListGenerationTasks(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	out := make([]GenerationTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, generationTaskDTO(task))
	}
	return out, nil
}

func (s *Service) ListAllGenerationTasks(ctx context.Context) ([]GenerationTaskDTO, error) {
	tasks, err := s.svc.ListAllGenerationTasks(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]GenerationTaskDTO, 0, len(tasks))
	for _, task := range tasks {
		out = append(out, generationTaskDTO(task))
	}
	return out, nil
}

func (s *Service) DeleteGenerationTask(ctx context.Context, taskID string) error {
	return s.svc.DeleteGenerationTask(ctx, taskID)
}

func (s *Service) ApproveSection(ctx context.Context, taskID, sectionID string, revision int) (ReportSectionDTO, error) {
	section, err := s.svc.ApproveSection(ctx, taskID, sectionID, revision)
	if err != nil {
		return ReportSectionDTO{}, err
	}
	return reportSectionDTO(*section), nil
}

func (s *Service) RegenerateSection(ctx context.Context, taskID, sectionID string, revision int) (ReportSectionDTO, error) {
	section, err := s.svc.RegenerateSection(ctx, taskID, sectionID, revision)
	if err != nil {
		return ReportSectionDTO{}, err
	}
	return reportSectionDTO(*section), nil
}

func (s *Service) RewriteSelection(ctx context.Context, req RewriteSelectionRequestDTO) (ReportSectionDTO, error) {
	section, err := s.svc.RewriteSelection(ctx, req.TaskID, req.SectionID, req.Old, req.New, req.Revision)
	if err != nil {
		return ReportSectionDTO{}, err
	}
	return reportSectionDTO(*section), nil
}

func (s *Service) ContinueSection(ctx context.Context, req ContinueSectionRequestDTO) (ReportSectionDTO, error) {
	section, err := s.svc.ContinueSection(ctx, req.TaskID, req.SectionID, req.Instruction, req.Revision)
	if err != nil {
		return ReportSectionDTO{}, err
	}
	return reportSectionDTO(*section), nil
}

func (s *Service) ExportReport(ctx context.Context, taskID string) (ReportExportDTO, error) {
	export, err := s.svc.ExportReport(ctx, taskID)
	if err != nil {
		return ReportExportDTO{}, err
	}
	return ReportExportDTO{
		ArtifactID: export.ArtifactID, Ref: export.Ref, URI: export.URI,
		Version: export.Version, SHA256: export.SHA256,
	}, nil
}

func generationHandleDTO(handle *appsvc.GenerationHandle) GenerationHandleDTO {
	if handle == nil {
		return GenerationHandleDTO{}
	}
	return GenerationHandleDTO{
		TaskID: handle.Task.ID, RunID: handle.RunID,
		Events: handle.Events(), Abort: handle.Abort,
	}
}

// ExtendBudget grows a paused or failed task's token budget (T3 R-10).
func (s *Service) ExtendBudget(ctx context.Context, taskID string, additionalTokens int64) (GenerationTaskDTO, error) {
	task, err := s.svc.ExtendBudget(ctx, taskID, additionalTokens)
	if err != nil {
		return GenerationTaskDTO{}, err
	}
	return generationTaskDTO(*task), nil
}

func generationTaskDTO(task domain.GenerationTask) GenerationTaskDTO {
	outline := make([]OutlineItemDTO, 0, len(task.Outline))
	for _, item := range task.Outline {
		outline = append(outline, OutlineItemDTO{ID: item.ID, Title: item.Title, Requirements: item.Requirements})
	}
	sections := make([]ReportSectionDTO, 0, len(task.Sections))
	for _, section := range task.Sections {
		sections = append(sections, reportSectionDTO(section))
	}
	return GenerationTaskDTO{
		ID: task.ID, ConversationID: task.ConversationID, ProjectID: task.ProjectID, Title: task.Title,
		ModelRef: task.ModelRef, ProviderID: task.ProviderID, ModeID: task.ModeID, Status: string(task.Status),
		Outline: outline, OutlineApproved: task.OutlineApproved, Sections: sections,
		BudgetTokens: task.BudgetTokens, UsedTokens: task.UsedTokens,
		ContinuitySummary: task.ContinuitySummary, References: task.References,
		ArtifactIDs: task.ArtifactIDs, CurrentRunID: task.CurrentRunID,
	}
}

func reportSectionDTO(section domain.ReportSection) ReportSectionDTO {
	return ReportSectionDTO{
		ID: section.ID, TaskID: section.TaskID, OutlineID: section.OutlineID,
		Position: section.Position, Title: section.Title, Requirements: section.Requirements,
		State: string(section.State), Content: section.Content, ArtifactID: section.ArtifactID,
		Version: section.Version, Revision: section.Revision,
	}
}
