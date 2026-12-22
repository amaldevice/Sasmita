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
	"github.com/amaldevice/sasmita/internal/persistence/repositories"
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
// An empty ConversationID creates a standalone Report with no chat and no
// hidden/system conversation; ProjectID optionally links it to a Project.
func (s *Service) StartGeneration(ctx context.Context, req domain.StartGenerationRequest) (*GenerationHandle, error) {
	if req.ConversationID != "" {
		if _, err := s.store.GetConversation(ctx, req.ConversationID); err != nil {
			return nil, err
		}
	}
	provider, kind, err := s.providerForRun(ctx, req.ProviderID)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, ErrProviderUnavailable
	}
	if kind == domain.ProviderACP {
		return nil, domain.ErrUnsupportedProviderForReports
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
	outline = normalizeOutlineIDs(outline)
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
		ID: taskID, ConversationID: req.ConversationID, ProjectID: req.ProjectID, Title: req.Title,
		Prompt: req.Prompt, ModelRef: modelRef, ProviderID: req.ProviderID, ModeID: generationModeID(req.ModeID),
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
		if end, ok := matchJSONArray(raw[i:]); ok {
			raw = raw[i : i+end+1]
		} else if j := strings.LastIndex(raw, "]"); j > i {
			raw = raw[i : j+1]
		} else {
			raw = raw[i:]
		}
	}
	var items []domain.OutlineItem
	if err := json.Unmarshal([]byte(raw), &items); err != nil {
		return nil, domain.ErrOutlineRequired
	}
	return normalizeOutlineIDs(items), nil
}

// generationModeID keeps an explicit request mode and falls back to penulisan
// only when the caller sent none (R-14).
func generationModeID(req string) string {
	if strings.TrimSpace(req) == "" {
		return modes.ModePenulisan
	}
	return req
}

// normalizeOutlineIDs assigns default unique o{i+1} IDs to outline items that
// arrive with an empty or duplicated ID, so continuity tracking never treats
// two different sections as the same plan entry.
func normalizeOutlineIDs(items []domain.OutlineItem) []domain.OutlineItem {
	seen := make(map[string]bool, len(items))
	for i := range items {
		id := strings.TrimSpace(items[i].ID)
		if id == "" || seen[id] {
			id = fmt.Sprintf("o%d", i+1)
			for n := 2; seen[id]; n++ {
				id = fmt.Sprintf("o%d-%d", i+1, n)
			}
		}
		seen[id] = true
		items[i].ID = id
	}
	return items
}

// matchJSONArray returns the end offset (relative to raw, which must start
// with '[') of the JSON array that starts at offset 0. Brackets inside
// double-quoted strings (with backslash escapes) do not affect depth, so
// trailing prose like "[1]" after the array cannot extend the match.
func matchJSONArray(raw string) (int, bool) {
	depth := 0
	inString := false
	escaped := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if inString {
			if escaped {
				escaped = false
				continue
			}
			if c == '\\' {
				escaped = true
				continue
			}
			if c == '"' {
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '[':
			depth++
		case ']':
			depth--
			if depth == 0 {
				return i, true
			}
		}
	}
	return 0, false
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
	return s.beginGenerationRun(ctx, task, "", domain.GenerationAwaitingOutline)
}

// ResumeGeneration continues at the next queued section. A task whose run was
// interrupted by startup recovery is paused with its drafting section returned
// to queued, so resume never repeats a finished section.
func (s *Service) ResumeGeneration(ctx context.Context, taskID string) (*GenerationHandle, error) {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	from := task.Status
	if from != domain.GenerationPaused && from != domain.GenerationFailed {
		return nil, domain.ErrIllegalTransition
	}
	if !task.OutlineApproved {
		return nil, domain.ErrIllegalTransition
	}
	return s.beginGenerationRun(ctx, task, task.CurrentRunID, from)
}

// PauseGeneration stops work without discarding completed sections. The current
// section goes back to queued and will be drafted again on resume. Status and
// section reset are one durable transition; a failed write is returned, not
// left for the next reload to discover.
func (s *Service) PauseGeneration(ctx context.Context, taskID string) error {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return err
	}
	if !task.Status.CanTransitionTo(domain.GenerationPaused) {
		return domain.ErrIllegalTransition
	}
	runID := task.CurrentRunID
	now := s.cfg.Now()
	// The durable settle commits first: cancelling the run afterwards only
	// wakes the drafting goroutine, which then sees the settled task and
	// stops cleanly instead of racing the transition.
	if err := s.store.SettleGenerationTask(ctx, taskID, task.Status, domain.GenerationPaused, runID, now); err != nil {
		return err
	}
	if runID != "" {
		_ = s.runtime.Cancel(runID)
	}
	task.Status = domain.GenerationPaused
	task.UpdatedAt = now
	return nil
}

// CancelGeneration ends a task permanently; unlike pause it cannot be resumed.
// It uses the same section durability boundary as pause, so no in-flight draft
// survives the cancellation.
func (s *Service) CancelGeneration(ctx context.Context, taskID string) error {
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return err
	}
	if !task.Status.CanTransitionTo(domain.GenerationCancelled) {
		return domain.ErrIllegalTransition
	}
	runID := task.CurrentRunID
	now := s.cfg.Now()
	// Same ordering as pause: settle durably first, then wake the goroutine.
	if err := s.store.SettleGenerationTask(ctx, taskID, task.Status, domain.GenerationCancelled, runID, now); err != nil {
		return err
	}
	if runID != "" {
		_ = s.runtime.Cancel(runID)
	}
	task.Status = domain.GenerationCancelled
	task.UpdatedAt = now
	return nil
}

// ExtendBudget adds tokens to a paused or failed task's budget so drafting can
// resume after a budget pause. Only settled-but-resumable tasks may grow; a
// drafting task already owns its budget and terminal tasks never resume.
func (s *Service) ExtendBudget(ctx context.Context, taskID string, additionalTokens int64) (*domain.GenerationTask, error) {
	if additionalTokens <= 0 {
		return nil, domain.ErrInvalidArgument
	}
	task, err := s.store.GetGenerationTask(ctx, taskID)
	if err != nil {
		return nil, err
	}
	if task.Status != domain.GenerationPaused && task.Status != domain.GenerationFailed {
		return nil, domain.ErrIllegalTransition
	}
	task.BudgetTokens = min(task.BudgetTokens+additionalTokens, maxGenerationBudget)
	task.UpdatedAt = s.cfg.Now()
	if err := s.store.UpdateGenerationTask(ctx, task); err != nil {
		return nil, err
	}
	return task, nil
}

func (s *Service) GetGenerationTask(ctx context.Context, taskID string) (*domain.GenerationTask, error) {
	return s.store.GetGenerationTask(ctx, taskID)
}

func (s *Service) ListGenerationTasks(ctx context.Context, conversationID string) ([]domain.GenerationTask, error) {
	return s.store.ListGenerationTasks(ctx, conversationID)
}

// ListAllGenerationTasks returns every Report across conversations, standalone
// rows included, newest first. It backs the standalone Report history list.
func (s *Service) ListAllGenerationTasks(ctx context.Context) ([]domain.GenerationTask, error) {
	return s.store.ListAllGenerationTasks(ctx)
}

// DeleteGenerationTask removes one Report and its sections. A linked
// conversation is untouched: deleting a Report never deletes a chat. The
// active run is read and the task deleted in one transaction, then that run
// is cancelled (#272, bug 5): a drafting provider stops instead of burning
// tokens on a Report that no longer exists, and the run exits through the
// single finish funnel with a final status and a closed stream. Deleting a
// paused or completed Report cancels a run that has already wound down, so
// it succeeds with no effect on any other run.
func (s *Service) DeleteGenerationTask(ctx context.Context, taskID string) error {
	runID, err := s.store.DeleteGenerationTaskWithRun(ctx, taskID)
	if err != nil {
		return err
	}
	if runID != "" {
		_ = s.runtime.Cancel(runID)
	}
	return nil
}

// beginGenerationRun starts a drafting attempt from a state the caller has
// already read. "from" is the optimistic token checked at the repository
// boundary; approval, run ownership and section resets are persisted with the
// status change rather than relying on the caller's in-memory copy.
func (s *Service) beginGenerationRun(ctx context.Context, task *domain.GenerationTask, originalRunID string, from domain.GenerationStatus) (*GenerationHandle, error) {
	provider, kind, err := s.providerForRun(ctx, task.ProviderID)
	if err != nil {
		return nil, err
	}
	if provider == nil {
		return nil, ErrProviderUnavailable
	}
	if kind == domain.ProviderACP {
		return nil, domain.ErrUnsupportedProviderForReports
	}
	if _, next := nextGenerationSection(task); next == nil {
		now := s.cfg.Now()
		if err := s.store.CompleteGenerationTask(ctx, task.ID, from, now); err != nil {
			return nil, err
		}
		task.Status = domain.GenerationCompleted
		task.UpdatedAt = now
		return &GenerationHandle{Task: task}, nil
	}
	now := s.cfg.Now()
	run := &domain.Run{
		ID: s.cfg.NewID(), ConversationID: task.ConversationID, Status: domain.RunQueued,
		ModelRef: task.ModelRef, ModeID: generationModeID(task.ModeID), ProviderID: task.ProviderID,
		StartedAt: now, OriginalRunID: originalRunID,
	}
	// The run row and the drafting transition commit atomically: a rejected
	// transition leaves no orphaned queued run behind (R-12).
	if err := s.store.StartGenerationRunTx(ctx, run, task.ID, from, now); err != nil {
		return nil, err
	}
	task.CurrentRunID = run.ID
	task.Status = domain.GenerationDrafting
	task.OutlineApproved = true
	task.UpdatedAt = now
	stream := newEventStream(128)
	if err := s.emit(ctx, stream, run.ID, domain.EventRunQueued,
		domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunQueued)}); err != nil {
		return nil, err
	}
	s.emitResetSections(ctx, stream, run, task)
	runCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	handle := &GenerationHandle{Task: task, RunID: run.ID, stream: stream}
	s.runtime.Register(run.ID, cancel, func(eventType string, payload json.RawMessage, important bool) error {
		return s.emitRaw(context.WithoutCancel(ctx), stream, run.ID, eventType, payload, important)
	})
	go s.executeGeneration(runCtx, run, task.ID, provider, stream, cancel)
	return handle, nil
}

// emitResetSections reports sections the caller saw in-flight but that the
// guarded resume transition has already returned to queued in the database.
func (s *Service) emitResetSections(ctx context.Context, stream *eventStream, run *domain.Run, task *domain.GenerationTask) {
	if stream == nil || run == nil {
		return
	}
	for i := range task.Sections {
		if task.Sections[i].State != domain.SectionDrafting {
			continue
		}
		section := task.Sections[i]
		section.State = domain.SectionQueued
		section.UpdatedAt = s.cfg.Now()
		s.emitGenerationSection(ctx, stream, run, task, &section)
	}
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
					domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(task.Status)})
			} else {
				s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCompleted,
					domain.EventRunCompleted, domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
			}
			return
		}
		index, section := nextGenerationSection(task)
		if section == nil {
			now := s.cfg.Now()
			if err := s.store.CompleteGenerationTaskForRun(persistCtx, taskID, run.ID, task.Status, now); err != nil {
				s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
				return
			}
			task.Status = domain.GenerationCompleted
			task.UpdatedAt = now
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCompleted,
				domain.EventRunCompleted, domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
			return
		}
		if ctx.Err() != nil {
			if err := s.store.ResetDraftingSectionsForRun(persistCtx, taskID, run.ID, s.cfg.Now()); err != nil {
				s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
				return
			}
			s.emitResetSections(persistCtx, stream, run, task)
			s.finishGenerationStopped(persistCtx, stream, run, task)
			return
		}

		history := generationHistory(task, section)
		estimate := modes.EstimateSwitch(history).EstimatedTokens
		remaining := task.BudgetTokens - task.UsedTokens
		if remaining <= 0 || estimate >= remaining {
			s.emitGenerationBudget(persistCtx, stream, run.ID, task.ID, task.BudgetTokens, task.UsedTokens, true)
			if err := s.store.SettleGenerationTask(persistCtx, taskID, task.Status, domain.GenerationPaused, run.ID, s.cfg.Now()); err != nil {
				s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
				return
			}
			task.Status = domain.GenerationPaused
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCompleted,
				domain.EventRunCompleted, domain.StatusPayload{Envelope: envelope(), Status: string(domain.RunCompleted)})
			return
		}

		// Commit the drafting state before the provider request: a crash here
		// leaves a section that resume can safely draft again.
		section.State = domain.SectionDrafting
		section.UpdatedAt = s.cfg.Now()
		if err := s.store.BeginGenerationSection(persistCtx, taskID, run.ID, section); err != nil {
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
			if err := s.store.ResetDraftingSectionsForRun(persistCtx, taskID, run.ID, s.cfg.Now()); err != nil {
				s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
				return
			}
			s.emitResetSections(persistCtx, stream, run, task)
			s.finishGenerationStopped(persistCtx, stream, run, task)
			return
		}
		// Startup recovery or a user action may have settled this run/task while
		// a provider was still blocked. Both boundaries already returned the
		// section to queued; the abandoned goroutine must not write a completed
		// section or stale progress over the durable state.
		live, err := s.store.GetRun(persistCtx, run.ID)
		if err != nil || live.Status != domain.RunRunning {
			// Not running (interrupted by recovery, already final, or the
			// row is gone): exit through the shared funnel, which writes a
			// final status only if the run has none yet and always closes
			// the stream exactly once (#272).
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
				domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(domain.GenerationCancelled)})
			return
		}
		liveTask, err := s.store.GetGenerationTask(persistCtx, taskID)
		if err != nil || liveTask.Status != domain.GenerationDrafting || liveTask.CurrentRunID != run.ID {
			// The task is gone (deleted while drafting), settled, or owned
			// by a successor run. Nothing may be written back; exit through
			// the shared funnel so the run still reaches a final status and
			// its stream is closed (#272).
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
				domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(domain.GenerationCancelled)})
			return
		}
		if streamErr != nil {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, streamErr)
			return
		}

		section.State = domain.SectionDone
		section.Content = body.String()
		// An empty model turn is a provider failure, not a finished section:
		// committing it would mark the plan done while writing nothing.
		if strings.TrimSpace(section.Content) == "" {
			s.failGeneration(ctx, persistCtx, run, stream, taskID, errors.New("model returned an empty section"))
			return
		}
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
		task.Sections[index] = *section
		var usedDelta int64
		if usage != nil {
			usedDelta = usage.InputTokens + usage.OutputTokens
			// Record provider-reported Report tokens in usage_records against
			// this run, like chat turns do via persistUsage.
			s.persistUsage(persistCtx, run, usage, 0, 0)
		} else {
			usedDelta = modes.EstimateSwitch([]domain.Message{{
				Role: domain.RoleAssistant, Content: domain.TextContent(section.Content),
			}}).EstimatedTokens
		}
		task.UsedTokens += usedDelta
		task.ArtifactIDs = append(task.ArtifactIDs, section.ArtifactID)
		task.References = append(task.References,
			fmt.Sprintf("%d. %s (%s)", section.Position, section.Title, section.ArtifactID))
		if len(task.References) > maxHeldReferences {
			task.References = task.References[len(task.References)-maxHeldReferences:]
		}
		task.ContinuitySummary = continuitySummary(task)
		task.UpdatedAt = s.cfg.Now()
		// Section completion and task progress commit together, guarded by
		// the durable drafting state and run. A pause/cancel/resume that
		// landed first rejects with ErrIllegalTransition: that is a normal
		// stop, not a failure, so the run is cancelled without RunFailed.
		// Additive progress (#273): only this section's delta and artifact ID
		// travel to the commit; the repository adds them to the stored task
		// row, so an export marker installed mid-draft is not overwritten by
		// this loop's pre-provider snapshot.
		progress := repositories.GenerationProgress{
			UsedDelta: usedDelta, ArtifactIDs: []string{section.ArtifactID},
			References: task.References, ContinuitySummary: task.ContinuitySummary,
		}
		if err := s.store.CommitFinishedSection(persistCtx, taskID, run.ID, section, progress, task.UpdatedAt); err != nil {
			if errors.Is(err, domain.ErrIllegalTransition) {
				if settled, loadErr := s.store.GetGenerationTask(persistCtx, taskID); loadErr == nil &&
					(settled.Status == domain.GenerationPaused || settled.Status == domain.GenerationCancelled || settled.Status == domain.GenerationFailed) {
					s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
						domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(settled.Status)})
					return
				}
			}
			s.failGeneration(ctx, persistCtx, run, stream, taskID, err)
			return
		}
		s.emitGenerationSection(persistCtx, stream, run, task, section)
		s.emitGenerationBudget(persistCtx, stream, run.ID, task.ID, task.BudgetTokens, task.UsedTokens, false)
	}
}

// stoppedGenerationMessage names a settled stop accurately: a cancelled
// report says cancelled, a paused one says paused, anything else stopped.
func stoppedGenerationMessage(status domain.GenerationStatus) string {
	switch status {
	case domain.GenerationCancelled:
		return "report cancelled"
	case domain.GenerationPaused:
		return "report paused"
	default:
		return "report stopped"
	}
}

// finishGenerationStopped closes a run whose task settled (paused, cancelled
// or failed) while the provider was still working. It is a normal stop, not
// a failure: no RunFailed and no error surfaced.
func (s *Service) finishGenerationStopped(ctx context.Context, stream *eventStream, run *domain.Run, task *domain.GenerationTask) {
	message := stoppedGenerationMessage(task.Status)
	if fresh, err := s.store.GetGenerationTask(ctx, task.ID); err == nil {
		message = stoppedGenerationMessage(fresh.Status)
	}
	s.finishGenerationRun(ctx, stream, run.ID, domain.RunCancelled,
		domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: message})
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

// finishGenerationRun is the single exit funnel for every executeGeneration
// path (#272): it writes the run's final status and closes the stream via
// emitTerminal. A run that already has a final status, or was interrupted
// by startup recovery, is never overwritten — only its stream is closed.
func (s *Service) finishGenerationRun(ctx context.Context, stream *eventStream, runID string, status domain.RunStatus, eventType string, payload any) {
	if live, err := s.store.GetRun(ctx, runID); err == nil &&
		(live.Status.Terminal() || live.Status == domain.RunInterrupted) {
		s.emitTerminal(ctx, stream, runID, eventType, payload)
		return
	}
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
	now := s.cfg.Now()
	// Failure settles the task exactly like pause/cancel: status and section
	// reset are one durable transition, guarded by the state the store owns.
	task, err := s.store.GetGenerationTask(persistCtx, taskID)
	if errors.Is(err, domain.ErrNotFound) {
		// The task was deleted (#272): there is nothing to settle and
		// nothing to fail. The run still exits through the shared funnel
		// as cancelled, with its stream closed.
		s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
			domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(domain.GenerationCancelled)})
		return
	}
	if err == nil {
		// The settle is tied to this run's own ID (#271, bug 4): passing the
		// task's current run would let a stale run fail its successor's task
		// whenever that successor is the recorded owner.
		resetErr := s.store.SettleGenerationTask(persistCtx, taskID, task.Status, domain.GenerationFailed, run.ID, now)
		if resetErr == nil {
			s.emitResetSections(persistCtx, stream, run, task)
		} else if errors.Is(resetErr, domain.ErrIllegalTransition) {
			// A run that no longer owns a drafting task stops as cancelled
			// without touching the task or its sections.
			if fresh, loadErr := s.store.GetGenerationTask(persistCtx, taskID); loadErr == nil &&
				(fresh.CurrentRunID != run.ID || fresh.Status != domain.GenerationDrafting) {
				s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
					domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(fresh.Status)})
				return
			}
		} else if errors.Is(resetErr, domain.ErrNotFound) {
			s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunCancelled,
				domain.EventRunCancelled, domain.ErrorPayload{Envelope: envelope(), Message: stoppedGenerationMessage(domain.GenerationCancelled)})
			return
		} else {
			cause = resetErr
		}
	}
	s.finishGenerationRun(persistCtx, stream, run.ID, domain.RunFailed,
		domain.EventRunFailed, domain.ErrorPayload{Envelope: envelope(), Message: cause.Error()})
}
