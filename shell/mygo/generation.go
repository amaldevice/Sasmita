package main

// Long-form report bindings. Every call crosses desktop.Bindings; MyGo only
// adapts the typed event channel (TAD §18, ADR-0002).

import (
	"context"

	"github.com/amaldevice/sasmita/internal/desktop"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/egoist/mygo"
)

// StartGeneration only creates and plans a task; no run exists until the user
// approves the outline, so there is nothing to stream yet.
func (s *shellService) StartGeneration(ctx context.Context, req desktop.StartGenerationRequestDTO) (string, error) {
	handle, err := s.bindings.StartGeneration(ctx, req)
	if err != nil {
		return "", err
	}
	return handle.TaskID, nil
}

func (s *shellService) ApproveOutline(ctx context.Context, taskID string, events *mygo.Channel[domain.RunEvent]) (string, error) {
	handle, err := s.bindings.ApproveOutline(ctx, taskID)
	if err != nil {
		return "", err
	}
	return streamRun(ctx, generationStreamHandle(handle), events)
}

func (s *shellService) PauseGeneration(ctx context.Context, taskID string) error {
	return s.bindings.PauseGeneration(ctx, taskID)
}

func (s *shellService) ResumeGeneration(ctx context.Context, taskID string, events *mygo.Channel[domain.RunEvent]) (string, error) {
	handle, err := s.bindings.ResumeGeneration(ctx, taskID)
	if err != nil {
		return "", err
	}
	return streamRun(ctx, generationStreamHandle(handle), events)
}

func (s *shellService) CancelGeneration(ctx context.Context, taskID string) error {
	return s.bindings.CancelGeneration(ctx, taskID)
}

func (s *shellService) GetGenerationTask(ctx context.Context, taskID string) (desktop.GenerationTaskDTO, error) {
	return s.bindings.GetGenerationTask(ctx, taskID)
}

func (s *shellService) ListGenerationTasks(ctx context.Context, conversationID string) ([]desktop.GenerationTaskDTO, error) {
	return s.bindings.ListGenerationTasks(ctx, conversationID)
}

func (s *shellService) ListAllGenerationTasks(ctx context.Context) ([]desktop.GenerationTaskDTO, error) {
	return s.bindings.ListAllGenerationTasks(ctx)
}

func (s *shellService) DeleteGenerationTask(ctx context.Context, taskID string) error {
	return s.bindings.DeleteGenerationTask(ctx, taskID)
}

func (s *shellService) ExtendBudget(ctx context.Context, taskID string, additionalTokens int64) (desktop.GenerationTaskDTO, error) {
	return s.bindings.ExtendBudget(ctx, taskID, additionalTokens)
}

// Long-form editing and export are synchronous pass-throughs. Storage and the
// immutable-version rules live in appsvc/artifacts, never in the shell (ADR-0002).

func (s *shellService) ApproveSection(ctx context.Context, taskID, sectionID string, revision int) (desktop.ReportSectionDTO, error) {
	return s.bindings.ApproveSection(ctx, taskID, sectionID, revision)
}

func (s *shellService) RegenerateSection(ctx context.Context, taskID, sectionID string, revision int) (desktop.ReportSectionDTO, error) {
	return s.bindings.RegenerateSection(ctx, taskID, sectionID, revision)
}

func (s *shellService) RewriteSelection(ctx context.Context, req desktop.RewriteSelectionRequestDTO) (desktop.ReportSectionDTO, error) {
	return s.bindings.RewriteSelection(ctx, req)
}

func (s *shellService) ContinueSection(ctx context.Context, req desktop.ContinueSectionRequestDTO) (desktop.ReportSectionDTO, error) {
	return s.bindings.ContinueSection(ctx, req)
}

func (s *shellService) ExportReport(ctx context.Context, taskID string) (desktop.ReportExportDTO, error) {
	return s.bindings.ExportReport(ctx, taskID)
}

// The generation handle has the same streaming shape as a chat run handle;
// reusing streamRun keeps backpressure and terminal handling in one place.
func generationStreamHandle(handle desktop.GenerationHandleDTO) desktop.RunHandleDTO {
	return desktop.RunHandleDTO{
		RunID: handle.RunID, Events: handle.Events, Abort: handle.Abort,
	}
}
