package appsvc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/amaldevice/sasmita/internal/artifacts"
	ctxlayout "github.com/amaldevice/sasmita/internal/context"
	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
	"github.com/amaldevice/sasmita/internal/modes"
)

const (
	defaultGenerationBudget = 32_000
	maxGenerationBudget     = 128_000
	generationReserveTokens = 2_048
	maxContinuityFacts      = 8
	maxHeldReferences       = 3
)

var closedGenerationEvents = func() <-chan domain.RunEvent {
	ch := make(chan domain.RunEvent)
	close(ch)
	return ch
}()

// GenerationHandle is the run stream of a drafting task. A task that only
// created or approved an outline has no stream until a run begins.
type GenerationHandle struct {
	Task   *domain.GenerationTask
	RunID  string
	stream *eventStream
}

func (h *GenerationHandle) Events() <-chan domain.RunEvent {
	if h == nil || h.stream == nil {
		return closedGenerationEvents
	}
	return h.stream.ch
}

func (h *GenerationHandle) Abort() {
	if h != nil && h.stream != nil {
		h.stream.abort()
	}
}

// StartGeneration creates a task with queued sections. The outline is supplied
// by the caller (a planning step) or produced by one provider turn. No drafting
// happens until ApproveOutline, so the user can correct the structure first.
func (s *Service) StartGeneration(ctx context.Context, req domain.StartGenerationRequest) (*GenerationHandle, error) {
	if strings.TrimSpace(req.ConversationID) == "" {
		return nil, domain.ErrInvalidArgument
	}
	if _, err := s.store.GetConversation(ctx, req.ConversationID); err != nil {
		return nil, err
	}
	provider, _, err := s.providerForRun(ctx, req.ProviderID)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, ErrProviderUnavailable
	}
	modelRef := req.ModelRef
	if modelRef == "" {
		modelRef = s.cfg.DefaultModel
	}
	outline := append([]domain.OutlineItem(nil), req.Outline...)
	if len(outline) == 0 {
		outline, err = s.generateOutline(ctx, provider, modelRef, req.ConversationID, req.Prompt)
		if err != nil {
			return nil, err
		}
	}
	if len(outline) == 0 {
		return nil, domain.ErrOutlineRequired
	}
	if strings.TrimSpace(req.Title) == "" {
		req.Title = "Report"
	}
	now := s.cfg.Now()
	taskID := s.cfg.NewID()
	sections := make([]domain.ReportSection, 0, len(outline))
	for i, item := range outline {
		sections = append(sections, domain.ReportSection{
			ID: fmt.Sprintf("%s-s%d", taskID, i+1), TaskID: taskID,
			OutlineID: item.ID, Position: i + 1, Title: item.Title,
			Requirements: item.Requirements, State: domain.SectionQueued,
			Version: 1, CreatedAt: now, UpdatedAt: now,
		})
	}
	task := &domain.GenerationTask{
		ID: taskID, ConversationID: req.ConversationID, Title: req.Title,
		Prompt: req.Prompt, ModelRef: modelRef, ProviderID: req.ProviderID,
		Status: domain.GenerationAwaitingOutline, Outline: outline, Sections: sections,
		BudgetTokens: s.generationBudget(ctx, req.BudgetTokens, provider, modelRef),
		CreatedAt:    now, UpdatedAt: now,
	}
	if err := s.store.CreateGenerationTaskTx(ctx, task, now); err != nil {
		return nil, err
	}
	return &GenerationHandle{Task: task}, nil
}

// generateOutline asks the model for a bounded JSON plan. It is the only
// provider call before approval and never writes a section.
func (s *Service) generateOutline(ctx context.Context, provider model.ModelProvider, modelRef, conversationID, prompt string) ([]domain.OutlineItem, error) {
	prompt = strings.TrimSpace(prompt)
	if prompt == "" {
		return nil, domain.ErrOutlineRequired
	}
	instruction := "TASK: report-outline. Reply with a JSON array of objects with keys id, title, requirements. " +
		"Keep at most eight short sections and no prose around the JSON.\nRequest: " + prompt
	request := (ctxlayout.Builder{}).Build(conversationID, modelRef, "",
		[]domain.Message{{Role: domain.RoleUser, Content: domain.TextContent(instruction)}})
	var out strings.Builder
	if err := provider.Stream(ctx, request, func(ev model.StreamEvent) {
		if ev.Kind == model.EventTextDelta {
			out.WriteString(ev.Text)
		}
	}); err != nil {
		return nil, err
	}
	raw := strings.TrimSpace(out.String())
	if i := strings.Index(raw, "["); i >= 0 {
		raw = raw[i:]
	}
	if i := strings.LastIndex(raw, "]"); i >= 0 {
		raw = raw[:i+1]
	}
	var items []domain.OutlineItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, domain.ErrOutlineRequired
	}
	return items, nil
}

// generationBudget clamps a user budget to the provider's advertised context
// window when it has one, and to an app safety ceiling when it does not.
func (s *Service) generationBudget(ctx context.Context, requested int64, provider model.ModelProvider, modelRef string) int64 {
	limit := int64(maxGenerationBudget)
	if lister, ok := provider.(model.ModelLister); ok {
		if models, err := lister.ListModels(ctx); err == nil {
			for _, info := range models {
				if info.ID != modelRef {
					continue
				}
				if window := info.Capabilities.ContextWindow; window != nil && *window > 0 {
					limit = *window - generationReserveTokens
					if limit < 1024 {
						limit = 1024
					}
					break
				}
			}
		}
	}
	if requested <= 0 {
		return limit
	}
	if requested < limit {
		return requested
	}
	return limit
}

// ApproveOutline records the user's approval and starts the first draft run.
func (s *Service) ApproveOutline(ctx context.Context, taskID string) (*GenerationHandle, error) {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != domain.GenerationAwaitingOutline {
		return nil, domain.ErrIllegalTransition
	}
	task.OutlineApproved = true
	task.Status = domain.GenerationDrafting
	task.UpdatedAt = s.cfg.Now()
	return s.beginGenerationRun(ctx, task, "")
}

// ResumeGeneration continues at the next queued section. A task whose run was
// interrupted by startup recovery is paused with its drafting section returned
// to queued, so resume never repeats a finished section.
func (s *Service) ResumeGeneration(ctx context.Context, taskID string) (*GenerationHandle, error) {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	switch task.Status {
	case domain.GenerationPaused, domain.GenerationDrafting, domain.GenerationFailed:
	default:
		return nil, domain.ErrIllegalTransition
	}
	for i := range task.Sections {
		if task.Sections[i].State == domain.SectionDrafting {
			task.Sections[i].State = domain.SectionQueued
		}
	}
	return s.beginGenerationRun(ctx, task, task.CurrentRunID)
}

// PauseGeneration stops work without discarding completed sections. The current
// section goes back to queued and will be drafted again on resume.
func (s *Service) PauseGeneration(ctx context.Context, taskID string) error {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return err
	}
	if task.Status == domain.GenerationCompleted || task.Status == domain.GenerationCancelled {
		return domain.ErrIllegalTransition
	}
	if runID := task.CurrentRunID; runID != "" {
		_ = s.runtime.Cancel(runID)
	}
	task.Status = domain.GenerationPaused
	task.UpdatedAt = s.cfg.Now()
	if err := s.store.UpdateGenerationTask(ctx, task); err != nil {
		return err
	}
	s.resetDraftingSection(ctx, taskID, nil, nil)
	return nil
}

// CancelGeneration ends a task permanently; unlike pause it cannot be resumed.
func (s *Service) CancelGeneration(ctx context.Context, taskID string) error {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return err
	}
	if task.Status == domain.GenerationCompleted || task.Status == domain.GenerationCancelled {
		return domain.ErrIllegalTransition
	}
	if runID := task.CurrentRunID; runID != "" {
		_ = s.runtime.Cancel(runID)
	}
	task.Status = domain.GenerationCancelled
	task.UpdatedAt = s.cfg.Now()
	return s.store.UpdateGenerationTask(ctx, task)
}

func (s *Service) GetGenerationTask(ctx context.Context, taskID string) (*domain.GenerationTask, error) {
	return s.store.GetGenerationTask(ctx, taskID)
}

func (s *Service) ListGenerationTasks(ctx context.Context, conversationID string) ([]domain.GenerationTask, error) {
	return s.store.ListGenerationTasks(ctx, conversationID)
}

func (s *Service) beginGenerationRun(ctx context.Context, task *domain.GenerationTask, originalRunID string) (*GenerationHandle, error) {
	provider, _, err := s.providerForRun(ctx, task.ProviderID)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, ErrProviderUnavailable
	}
	if _, next := nextGenerationSection(task); next == nil {
		task.Status = domain.GenerationCompleted
		task.UpdatedAt = s.cfg.Now()
		if err := s.store.UpdateGenerationTask(ctx, task); err != nil {
			return nil, err
		}
		return &GenerationHandle{Task: task}, nil
	}
	now := s.cfg.Now()
	run := &domain.Run{
		ID: s.cfg.NewID(), ConversationID: task.ConversationID, Status: domain.RunQueued,
		ModelRef: task.ModelRef, ModeID: modes.ModePenulisan, ProviderID: task.ProviderID,
		StartedAt: now, OriginalRunID: originalRunID,
	}
	if err := s.store.StartRetryTx(ctx, run, now); err != nil {
		return nil, err
	}
	task.CurrentRunID = run.ID
	task.Status = domain.GenerationDrafting
	task.UpdatedAt = now
	if err := s.store.UpdateGenerationTask(ctx, task); err != nil {
		return nil, err
	}
	stream := newEventStream(128)
	if err := s.emit(ctx, stream, run.ID, domain.EventRunQueued,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunQueued)}); err != nil {
		return nil, err
	}
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	handle := &GenerationHandle{Task: task, RunID: run.ID, stream: stream}
	s.runtime.Register(run.ID, cancel, func(eventType string, payload json.RawMessage, important bool) error {
		return s.emitRaw(context.WithoutCancel(ctx), stream, run.ID, eventType, payload, important)
	})
	go s.executeGeneration(runCtx, run, task.ID, provider, stream, cancel)
	return handle, nil
}

func nextGenerationSection(task *domain.GenerationTask) (int, *domain.ReportSection) {
	for i := range task.Sections {
		switch task.Sections[i].State {
		case domain.SectionQueued, domain.SectionDrafting:
			return i, &task.Sections[i]
		}
	}
	return -1, nil
}

// generationHistory is the bounded active context of one section: the outline,
// a short continuity summary, selected references (titles only) and the current
// section's requirements. Prior section bodies never enter this view.
func generationHistory(task *domain.GenerationTask, section *domain.ReportSection) []domain.Message {
	var outline strings.Builder
	fmt.Fprintf(&outline, "TASK: long-form report outline\nTitle: %s\n", task.Title)
	for i, item := range task.Outline {
		fmt.Fprintf(&outline, "%d. %s", i+1, item.Title)
		if strings.TrimSpace(item.Requirements) != "" {
			outline.WriteString(" — " + item.Requirements)
		}
		outline.WriteString("\n")
	}
	messages := []domain.Message{{Role: domain.RoleUser, Content: domain.TextContent(outline.String())}}
	if summary := strings.TrimSpace(task.ContinuitySummary); summary != "" {
		messages = append(messages, domain.Message{
			Role: domain.RoleUser, Content: domain.TextContent("continuity summary\n" + summary),
		})
	}
	if len(task.References) > 0 {
		messages = append(messages, domain.Message{
			Role:    domain.RoleUser,
			Content: domain.TextContent("selected references (titles only; not full text):\n" + strings.Join(task.References, "\n")),
		})
	}
	requirement := fmt.Sprintf("GENERATE SECTION %d: %s\nRequirements: %s",
		section.Position, section.Title, section.Requirements)
	return append(messages, domain.Message{Role: domain.RoleUser, Content: domain.TextContent(requirement)})
}

func (s *Service) executeGeneration(ctx context.Context, run *domain.Run, taskID string, provider model.ModelProvider, stream *eventStream, cancel context.CancelFunc) {
	defer cancel()
	defer s.runtime.Finish(run.ID)
	persistCtx := context.WithoutCancel(ctx)

	if err := s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunPreparing, nil); err != nil {
		s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
		return
	}
	s.emit(persistCtx, stream, run.ID, domain.EventRunPreparing,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunPreparing)})
	if err := s.store.UpdateRunStatus(persistCtx, run.ID, domain.RunRunning, nil); err != nil {
		s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
		return
	}
	s.emit(persistCtx, stream, run.ID, domain.EventRunStarted,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunRunning)})

	for {
		task, err := s.store.GetGenerationTask(persistCtx, taskID)
		if err != nil {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
			return
		}
		if task.Status != domain.GenerationDrafting {
			if task.Status == domain.GenerationPaused || task.Status == domain.GenerationCancelled ||
				task.Status == domain.GenerationFailed {
				s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
					domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: "report stopped"})
			} else {
				s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCompleted,
					domain.EventRunCompleted, domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
			}
			return
		}
		index, section := nextGenerationSection(task)
		if section == nil {
			task.Status = domain.GenerationCompleted
			task.UpdatedAt = s.cfg.Now()
			if err := s.store.UpdateGenerationTask(persistCtx, task); err != nil {
				s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
				return
			}
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCompleted,
				domain.EventRunCompleted, domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
			return
		}
		if ctx.Err() != nil {
			s.resetDraftingSection(persistCtx, taskID, stream, run)
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
				domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: "report paused"})
			return
		}

		history := generationHistory(task, section)
		estimate := modes.EstimateSwitch(history).EstimatedTokens
		remaining := task.BudgetTokens - task.UsedTokens
		if remaining <= 0 || estimate >= remaining {
			s.emitGenerationBudget(persistCtx, stream, run.ID, task.ID, task.BudgetTokens, task.UsedTokens, true)
			task.Status = domain.GenerationPaused
			task.UpdatedAt = s.cfg.Now()
			_ = s.store.UpdateGenerationTask(persistCtx, task)
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCompleted,
				domain.EventRunCompleted, domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
			return
		}

		// Commit the drafting state before the provider request: a crash here
		// leaves a section that resume can safely draft again.
		section.State = domain.SectionDrafting
		section.UpdatedAt = s.cfg.Now()
		if err := s.store.UpdateGenerationSection(persistCtx, section); err != nil {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
			return
		}
		s.emitGenerationSection(persistCtx, stream, run, task, section)

		request := (ctxlayout.Builder{}).Build(task.ConversationID, task.ModelRef, run.ID, history)
		var body strings.Builder
		var usage *model.Usage
		streamErr := provider.Stream(ctx, request, func(ev model.StreamEvent) {
			switch ev.Kind {
			case model.EventTextDelta:
				body.WriteString(ev.Text)
			case model.EventUsage:
				usage = ev.Usage
			}
		})

		if ctx.Err() != nil || errors.Is(streamErr, context.Canceled) {
			s.resetDraftingSection(persistCtx, taskID, stream, run)
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
				domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: "report paused"})
			return
		}
		// Startup recovery may have interrupted this run while a provider was
		// still blocked. Recovery already returned the section to queued; the
		// abandoned goroutine must not write a completed section over it.
		live, err := s.store.GetRun(persistCtx, run.ID)
		if err != nil || live.Status != domain.RunRunning {
			return
		}
		if streamErr != nil {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, streamErr)
			return
		}

		section.State = domain.SectionDone
		section.Content = body.String()
		// Commit the finished paragraph as a real immutable version when an
		// artifact service is configured, so later revisions (#87) append to
		// the same artifact instead of creating an unrelated one.
		if s.cfg.Artifacts != nil {
			created, createErr := s.cfg.Artifacts.Create(persistCtx, artifacts.CreateInput{
				Source: body.String(), SourceKind: artifacts.SourceHTML,
			})
			if createErr != nil {
				s.failGeneration(ctx, persistCtx, run, stream, taskID, createErr)
				return
			}
			section.ArtifactID = created.ID
		} else {
			section.ArtifactID = fmt.Sprintf("report-%s-s%d", taskID, section.Position)
		}
		section.Version = 1
		section.UpdatedAt = s.cfg.Now()
		if err := s.store.UpdateGenerationSection(persistCtx, section); err != nil {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
			return
		}
		task.Sections[index] = *section
		if usage != nil {
			task.UsedTokens += usage.InputTokens + usage.OutputTokens
		} else {
			task.UsedTokens += modes.EstimateSwitch([]domain.Message{{
				Role: domain.RoleAssistant, Content: domain.TextContent(section.Content),
			}}).EstimatedTokens
		}
		task.ArtifactIDs = append(task.ArtifactIDs, section.ArtifactID)
		task.References = append(task.References,
			fmt.Sprintf("%d. %s (%s)", section.Position, section.Title, section.ArtifactID))
		if len(task.References) > maxHeldReferences {
			task.References = task.References[len(task.References)-maxHeldReferences:]
		}
		task.ContinuitySummary = continuitySummary(task)
		task.UpdatedAt = s.cfg.Now()
		if err := s.store.UpdateGenerationTask(persistCtx, task); err != nil {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
			return
		}
		s.emitGenerationSection(persistCtx, stream, run, task, section)
		s.emitGenerationBudget(persistCtx, stream, run.ID, task.ID, task.BudgetTokens, task.UsedTokens, false)
	}
}

// continuitySummary reuses context.Summary's fixed shape from compaction so the
// report's continuation context is deterministic and byte-stable. It records
// only titles and artifact IDs of finished sections, never their paragraphs.
func continuitySummary(task *domain.GenerationTask) string {
	summary := ctxlayout.Summary{Goal: []string{task.Title}}
	summary.Constraints = []string{"token budget " + strconv.FormatInt(task.BudgetTokens, 10)}
	for _, item := range task.Outline {
		finished := false
		for _, section := range task.Sections {
			if section.OutlineID == item.ID && (section.State == domain.SectionDone || section.State == domain.SectionApproved) {
				finished = true
				break
			}
		}
		if !finished {
			summary.Plan = append(summary.Plan, item.Title)
		}
	}
	for _, section := range task.Sections {
		if section.State != domain.SectionDone && section.State != domain.SectionApproved {
			continue
		}
		summary.Facts = append(summary.Facts,
			fmt.Sprintf("%d. %s (saved as %s)", section.Position, section.Title, section.ArtifactID))
	}
	if len(summary.Facts) > maxContinuityFacts {
		summary.Facts = summary.Facts[len(summary.Facts)-maxContinuityFacts:]
	}
	return summary.Render()
}

func (s *Service) emitGenerationSection(ctx context.Context, stream *eventStream, run *domain.Run, task *domain.GenerationTask, section *domain.ReportSection) {
	payload := domain.GenerationSectionPayload{
		Envelope: envelope(), TaskID: task.ID, RunID: run.ID,
		SectionID: section.ID, Position: section.Position, Title: section.Title,
		State: section.State,
	}
	if section.State == domain.SectionDone || section.State == domain.SectionApproved {
		payload.Content = section.Content
		payload.ArtifactID = section.ArtifactID
	}
	s.emit(ctx, stream, run.ID, domain.EventGenerationSection, payload)
}

func (s *Service) emitGenerationBudget(ctx context.Context, stream *eventStream, runID, taskID string, budget, used int64, exhausted bool) {
	payload := domain.GenerationBudgetPayload{
		Envelope: envelope(), TaskID: taskID, BudgetTokens: budget,
		UsedTokens: used, Estimated: true, Exhausted: exhausted,
	}
	s.emit(ctx, stream, runID, domain.EventGenerationBudget, payload)
}

func (s *Service) finishGenerationRun(ctx context.Context, stream *eventStream, runID string, status domain.RunStatus, eventType string, payload any) {
	if status == domain.RunCancelled {
		_ = s.store.UpdateRunStatus(ctx, runID, domain.RunCancelling, nil)
		s.emit(ctx, stream, runID, domain.EventRunCancelling,
			domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCancelling)})
	}
	now := s.cfg.Now()
	_ = s.store.UpdateRunStatus(ctx, runID, status, &now)
	s.emitTerminal(ctx, stream, runID, eventType, payload)
}

func (s *Service) failGeneration(ctx, persistCtx context.Context, run *domain.Run, stream *eventStream, taskID string, cause error) {
	s.resetDraftingSection(persistCtx, taskID, stream, run)
	task, err := s.store.GetGenerationTask(persistCtx, taskID)
	if err == nil {
		task.Status = domain.GenerationFailed
		task.UpdatedAt = s.cfg.Now()
		_ = s.store.UpdateGenerationTask(persistCtx, task)
	}
	s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunFailed,
		domain.EventRunFailed, domain.ErrorPayload{Envelope: envelope(), Message: cause.Error()})
}

// resetDraftingSection returns an in-flight section to queued. It is called on
// pause, cancel, failure and recovery; finished sections are never touched.
func (s *Service) resetDraftingSection(ctx context.Context, taskID string, stream *eventStream, run *domain.Run) {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return
	}
	for i := range task.Sections {
		if task.Sections[i].State != domain.SectionDrafting {
			continue
		}
		task.Sections[i].State = domain.SectionQueued
		task.Sections[i].UpdatedAt = s.cfg.Now()
		if err := s.store.UpdateGenerationSection(ctx, &task.Sections[i]); err != nil {
			continue
		}
		if stream != nil && run != nil {
			s.emitGenerationSection(ctx, stream, run, task, &task.Sections[i])
		}
	}
}
