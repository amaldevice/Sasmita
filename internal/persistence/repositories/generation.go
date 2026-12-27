package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// This file owns all SQL for ticket #86's generation tasks and sections. The
// report is stored beside canonical history but never rewrites it, and every
// finished section is committed on its own before the next one is drafted.

const generationTaskColumns = `id, conversation_id, title, prompt, model_ref, provider_id, status, outline_json,
	outline_approved, budget_tokens, used_tokens, continuity_summary, references_json,
	artifact_ids_json, current_run_id, project_id, mode_id, created_at, updated_at`

const generationSectionColumns = `id, task_id, outline_id, position, title, requirements,
	state, content, artifact_id, version, revision, created_at, updated_at`

func encodeStrings(values []string) string {
	if values == nil {
		values = []string{}
	}
	raw, _ := model.MarshalDeterministic(values)
	return string(raw)
}

func decodeGenStrings(raw string) []string {
	var out []string
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

func encodeOutline(items []domain.OutlineItem) string {
	if items == nil {
		items = []domain.OutlineItem{}
	}
	raw, _ := model.MarshalDeterministic(items)
	return string(raw)
}

func decodeOutline(raw string) []domain.OutlineItem {
	var out []domain.OutlineItem
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

// CreateGenerationTaskTx persists the task and all queued sections atomically.
func (s *Store) CreateGenerationTaskTx(ctx context.Context, task *domain.GenerationTask, touchedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO generation_tasks(`+generationTaskColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		task.ID, nullableID(task.ConversationID), task.Title, task.Prompt, task.ModelRef, task.ProviderID, string(task.Status),
		encodeOutline(task.Outline), genBoolInt(task.OutlineApproved),
		task.BudgetTokens, task.UsedTokens, task.ContinuitySummary,
		encodeStrings(task.References), encodeStrings(task.ArtifactIDs), task.CurrentRunID,
		task.ProjectID, task.ModeID,
		stamp(task.CreatedAt), stamp(task.UpdatedAt),
	); err != nil {
		return err
	}
	for _, section := range task.Sections {
		if err := insertGenerationSection(ctx, tx, section); err != nil {
			return err
		}
	}
	// A standalone Report has no conversation to touch.
	if task.ConversationID != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(touchedAt), task.ConversationID,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func genBoolInt(v bool) int {
	if v {
		return 1
	}
	return 0
}

func insertGenerationSection(ctx context.Context, tx *sql.Tx, section domain.ReportSection) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO generation_sections(`+generationSectionColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		section.ID, section.TaskID, section.OutlineID, section.Position, section.Title,
		section.Requirements, string(section.State), section.Content, section.ArtifactID,
		section.Version, section.Revision, stamp(section.CreatedAt), stamp(section.UpdatedAt))
	return err
}

func (s *Store) GetGenerationTask(ctx context.Context, id string) (*domain.GenerationTask, error) {
	task, err := scanGenerationTask(s.db.QueryRowContext(ctx,
		`SELECT `+generationTaskColumns+` FROM generation_tasks WHERE id = ?`, id))
	if err != nil {
		if err == sql.ErrNoRows {
			return nil, domain.ErrNotFound
		}
		return nil, err
	}
	sections, err := s.generationSections(ctx, id)
	if err != nil {
		return nil, err
	}
	task.Sections = sections
	return task, nil
}

func scanGenerationTask(row *sql.Row) (*domain.GenerationTask, error) {
	var task domain.GenerationTask
	var status, outline, references, artifacts, created, updated string
	var conversation sql.NullString
	var approved int
	if err := row.Scan(&task.ID, &conversation, &task.Title, &task.Prompt, &task.ModelRef, &task.ProviderID, &status,
		&outline, &approved, &task.BudgetTokens, &task.UsedTokens, &task.ContinuitySummary,
		&references, &artifacts, &task.CurrentRunID, &task.ProjectID, &task.ModeID, &created, &updated); err != nil {
		return nil, err
	}
	task.ConversationID = conversation.String
	task.Status = domain.GenerationStatus(status)
	task.OutlineApproved = approved != 0
	task.Outline = decodeOutline(outline)
	task.References = decodeGenStrings(references)
	task.ArtifactIDs = decodeGenStrings(artifacts)
	task.CreatedAt, task.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &task, nil
}

func (s *Store) generationSections(ctx context.Context, taskID string) ([]domain.ReportSection, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+generationSectionColumns+` FROM generation_sections WHERE task_id = ? ORDER BY position ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.ReportSection, 0)
	for rows.Next() {
		section, err := scanGenerationSection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *section)
	}
	return out, rows.Err()
}

type genRowScanner interface {
	Scan(dest ...any) error
}

func scanGenerationSection(row genRowScanner) (*domain.ReportSection, error) {
	var section domain.ReportSection
	var state, created, updated string
	if err := row.Scan(&section.ID, &section.TaskID, &section.OutlineID, &section.Position,
		&section.Title, &section.Requirements, &state, &section.Content, &section.ArtifactID,
		&section.Version, &section.Revision, &created, &updated); err != nil {
		return nil, err
	}
	section.State = domain.SectionState(state)
	section.CreatedAt, section.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &section, nil
}

func (s *Store) ListGenerationTasks(ctx context.Context, conversationID string) ([]domain.GenerationTask, error) {
	// An empty conversationID lists standalone Reports (NULL conversation);
	// a concrete ID never leaks them in.
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM generation_tasks WHERE conversation_id = ? OR (? = '' AND conversation_id IS NULL) ORDER BY rowid ASC`,
		conversationID, conversationID)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return s.generationTasksByIDs(ctx, ids)
}

// ListAllGenerationTasks returns every Report across conversations, standalone
// rows included, newest first. It backs the standalone Report history list.
func (s *Store) ListAllGenerationTasks(ctx context.Context) ([]domain.GenerationTask, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM generation_tasks ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	return s.generationTasksByIDs(ctx, ids)
}

// GenerationSectionArtifactIDs returns the set of artifact IDs owned by
// report sections. Section bodies are report internals: ListArtifacts drops
// these IDs so version artifacts never clutter the ArtifactLibrary, while
// export artifacts (tagged export: in the task row, never in sections) stay
// listed (R-13).
func (s *Store) GenerationSectionArtifactIDs(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT DISTINCT artifact_id FROM generation_sections WHERE artifact_id <> ''`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		if id != "" {
			out[id] = true
		}
	}
	return out, rows.Err()
}

func (s *Store) generationTasksByIDs(ctx context.Context, ids []string) ([]domain.GenerationTask, error) {
	out := make([]domain.GenerationTask, 0, len(ids))
	for _, id := range ids {
		task, err := s.GetGenerationTask(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, *task)
	}
	return out, nil
}

// DeleteGenerationTask removes one Report and its sections. The conversation
// (when linked) is untouched: deleting a Report never deletes a chat.
func (s *Store) DeleteGenerationTask(ctx context.Context, id string) error {
	_, err := s.DeleteGenerationTaskWithRun(ctx, id)
	return err
}

// DeleteGenerationTaskWithRun removes one Report and its sections and
// returns the task's current run ID, read inside the same transaction as
// the delete (#272). Reading the run and deleting the task atomically is
// what lets the caller cancel exactly the run that owned the task at
// deletion time: a resume that lands first is seen as the new owner, and a
// resume that lands after finds no task to resurrect.
func (s *Store) DeleteGenerationTaskWithRun(ctx context.Context, id string) (string, error) {
	var runID string
	err := withBusyRetry(ctx, 20, func() error {
		var err error
		runID, err = s.deleteGenerationTaskWithRunOnce(ctx, id)
		return err
	})
	if err != nil {
		return "", err
	}
	return runID, nil
}

func (s *Store) deleteGenerationTaskWithRunOnce(ctx context.Context, id string) (string, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	var currentRunID sql.NullString
	if err := tx.QueryRowContext(ctx,
		`SELECT current_run_id FROM generation_tasks WHERE id = ?`, id).Scan(&currentRunID); err != nil {
		if err == sql.ErrNoRows {
			return "", domain.ErrNotFound
		}
		return "", err
	}
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM generation_sections WHERE task_id = ?`, id); err != nil {
		return "", err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM generation_tasks WHERE id = ?`, id)
	if err != nil {
		return "", err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		if err != nil {
			return "", err
		}
		return "", domain.ErrNotFound
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return currentRunID.String, nil
}

// FindGenerationTaskByRun is the recovery hook: startup marks an active run
// interrupted and pauses the generation task that owned it.
func (s *Store) FindGenerationTaskByRun(ctx context.Context, runID string) (*domain.GenerationTask, error) {
	var id string
	err := s.db.QueryRowContext(ctx,
		`SELECT id FROM generation_tasks WHERE current_run_id = ? ORDER BY rowid DESC LIMIT 1`, runID).Scan(&id)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.GetGenerationTask(ctx, id)
}

const upsertGenerationSection = `INSERT INTO generation_sections(` + generationSectionColumns + `)
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		task_id = excluded.task_id, outline_id = excluded.outline_id,
		position = excluded.position, title = excluded.title,
		requirements = excluded.requirements, state = excluded.state,
		content = excluded.content, artifact_id = excluded.artifact_id,
		version = excluded.version, revision = excluded.revision,
		updated_at = excluded.updated_at`

func generationSectionArgs(section domain.ReportSection) []any {
	return []any{
		section.ID, section.TaskID, section.OutlineID, section.Position, section.Title,
		section.Requirements, string(section.State), section.Content, section.ArtifactID,
		section.Version, section.Revision, stamp(section.CreatedAt), stamp(section.UpdatedAt),
	}
}

// UpdateGenerationSection commits one section transition. This is the
// durability boundary: the next section is only drafted after this call
// returns, and the durable state decides whether the transition is legal.
func (s *Store) UpdateGenerationSection(ctx context.Context, section *domain.ReportSection) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.updateGenerationSectionOnce(ctx, section)
	})
}

func (s *Store) updateGenerationSectionOnce(ctx context.Context, section *domain.ReportSection) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRowContext(ctx,
		`SELECT state FROM generation_sections WHERE id = ?`, section.ID,
	).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if !domain.SectionState(current).CanTransitionTo(section.State) {
		return domain.ErrIllegalTransition
	}
	section.Revision++
	if _, err := tx.ExecContext(ctx, upsertGenerationSection, generationSectionArgs(*section)...); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateEditedSection commits a user edit or approval that carries the
// section revision it read (#276). Inside one transaction it checks that the
// task is editable (approved, not cancelled, not drafting), that the section
// is still finished, that the stored revision equals expectedRevision, and
// that the state transition is legal. A stale revision returns
// ErrSectionConflict with nothing written, so the writer's newer content
// survives. On success the stored revision is bumped and section.Revision is
// set to the new value.
func (s *Store) UpdateEditedSection(ctx context.Context, taskID string, section *domain.ReportSection, expectedRevision int) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.updateEditedSectionOnce(ctx, taskID, section, expectedRevision)
	})
}

func (s *Store) updateEditedSectionOnce(ctx context.Context, taskID string, section *domain.ReportSection, expectedRevision int) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	var approved int
	if err := tx.QueryRowContext(ctx,
		`SELECT status, outline_approved FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&status, &approved); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if approved == 0 || domain.GenerationStatus(status) == domain.GenerationCancelled ||
		domain.GenerationStatus(status) == domain.GenerationDrafting {
		return domain.ErrIllegalTransition
	}
	var currentState string
	var currentRevision int
	if err := tx.QueryRowContext(ctx,
		`SELECT state, revision FROM generation_sections WHERE id = ? AND task_id = ?`, section.ID, taskID,
	).Scan(&currentState, &currentRevision); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if currentRevision != expectedRevision {
		return domain.ErrSectionConflict
	}
	if !domain.SectionState(currentState).CanTransitionTo(section.State) {
		return domain.ErrIllegalTransition
	}
	section.Revision = currentRevision + 1
	if _, err := tx.ExecContext(ctx, upsertGenerationSection, generationSectionArgs(*section)...); err != nil {
		return err
	}
	return tx.Commit()
}

// AddTaskUsedTokens adds a token delta to the stored task total in one
// statement, without touching any other column (#276, following #273). It is
// used for tokens a provider already spent on a section edit that was later
// rejected as stale, and for the additive part of a committed edit. The delta
// is clamped at zero.
func (s *Store) AddTaskUsedTokens(ctx context.Context, taskID string, delta int64) error {
	if delta == 0 {
		return nil
	}
	return withBusyRetry(ctx, 20, func() error {
		res, err := s.db.ExecContext(ctx,
			`UPDATE generation_tasks SET used_tokens = MAX(0, used_tokens + ?) WHERE id = ?`, delta, taskID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

// AppendTaskArtifactID appends an artifact ID to the task's stored list inside
// one transaction, skipping duplicates (#276). It reads the current list, so
// an export marker or section artifact another writer installed meanwhile is
// never dropped.
func (s *Store) AppendTaskArtifactID(ctx context.Context, taskID, artifactID string) error {
	if artifactID == "" {
		return nil
	}
	return withBusyRetry(ctx, 20, func() error {
		return s.appendTaskArtifactIDOnce(ctx, taskID, artifactID)
	})
}

func (s *Store) appendTaskArtifactIDOnce(ctx context.Context, taskID, artifactID string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var stored string
	if err := tx.QueryRowContext(ctx,
		`SELECT artifact_ids_json FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&stored); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	ids := decodeGenStrings(stored)
	for _, existing := range ids {
		if existing == artifactID {
			return tx.Commit()
		}
	}
	ids = append(ids, artifactID)
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET artifact_ids_json = ? WHERE id = ?`, encodeStrings(ids), taskID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// RefreshContinuitySummary recomputes the derived continuity summary from the
// stored task and writes only that column and updated_at, in one transaction
// (#277). summarize must be pure: it may run again on a busy retry.
func (s *Store) RefreshContinuitySummary(ctx context.Context, taskID string, summarize func(*domain.GenerationTask) string, updatedAt time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.refreshContinuitySummaryOnce(ctx, taskID, summarize, updatedAt)
	})
}

func (s *Store) refreshContinuitySummaryOnce(ctx context.Context, taskID string, summarize func(*domain.GenerationTask) string, updatedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	task, err := scanGenerationTask(tx.QueryRowContext(ctx,
		`SELECT `+generationTaskColumns+` FROM generation_tasks WHERE id = ?`, taskID))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ErrNotFound
		}
		return err
	}
	if task.Sections, err = generationSectionsTx(ctx, tx, taskID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET continuity_summary = ?, updated_at = ? WHERE id = ?`,
		summarize(task), stamp(updatedAt), taskID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// draftingOwnerTx reports whether runID may write as the owning run: the
// task must still be drafting under exactly that run, read inside the same
// transaction as the write it guards (#271). A stale run that was paused and
// superseded by a resume fails here without touching any row.
func draftingOwnerTx(ctx context.Context, tx *sql.Tx, taskID, runID string) error {
	var status, currentRunID string
	if err := tx.QueryRowContext(ctx,
		`SELECT status, current_run_id FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&status, &currentRunID); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if runID == "" || domain.GenerationStatus(status) != domain.GenerationDrafting || currentRunID != runID {
		return domain.ErrIllegalTransition
	}
	return nil
}

// BeginGenerationSection is the run-owned write that marks a section
// drafting. It is deliberately separate from UpdateGenerationSection, which
// remains the user-edit path: a run may begin a section only while its task
// is drafting under that run, checked in the same transaction (#271).
func (s *Store) BeginGenerationSection(ctx context.Context, taskID, runID string, section *domain.ReportSection) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.beginGenerationSectionOnce(ctx, taskID, runID, section)
	})
}

func (s *Store) beginGenerationSectionOnce(ctx context.Context, taskID, runID string, section *domain.ReportSection) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := draftingOwnerTx(ctx, tx, taskID, runID); err != nil {
		return err
	}
	var current, sectionTaskID string
	if err := tx.QueryRowContext(ctx,
		`SELECT state, task_id FROM generation_sections WHERE id = ?`, section.ID,
	).Scan(&current, &sectionTaskID); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if sectionTaskID != taskID {
		return domain.ErrNotFound
	}
	if !domain.SectionState(current).CanTransitionTo(section.State) {
		return domain.ErrIllegalTransition
	}
	section.Revision++
	if _, err := tx.ExecContext(ctx, upsertGenerationSection, generationSectionArgs(*section)...); err != nil {
		return err
	}
	return tx.Commit()
}

// ResetDraftingSectionsForRun returns every in-flight section of a task to
// queued, but only for the run that currently owns the task. A run that lost
// ownership (pause -> resume) is rejected with ErrIllegalTransition and its
// successor's drafting section is left untouched (#271, bug 3).
func (s *Store) ResetDraftingSectionsForRun(ctx context.Context, taskID, runID string, updatedAt time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.resetDraftingSectionsForRunOnce(ctx, taskID, runID, updatedAt)
	})
}

func (s *Store) resetDraftingSectionsForRunOnce(ctx context.Context, taskID, runID string, updatedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := draftingOwnerTx(ctx, tx, taskID, runID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_sections SET state = ?, updated_at = ? WHERE task_id = ? AND state = ?`,
		string(domain.SectionQueued), stamp(updatedAt), taskID, string(domain.SectionDrafting)); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateGenerationTask persists task-level progress: budget usage, the
// continuity summary, artifact references and the owning run. Status changes
// are not allowed here: a stale in-memory task would otherwise revive a task
// that has since been paused, cancelled or recovered. Lifecycle changes go
// through the guarded semantic methods below.
func (s *Store) UpdateGenerationTask(ctx context.Context, task *domain.GenerationTask) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current string
	if err := tx.QueryRowContext(ctx,
		`SELECT status FROM generation_tasks WHERE id = ?`, task.ID,
	).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if domain.GenerationStatus(current) != task.Status {
		return domain.ErrIllegalTransition
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET title = ?, prompt = ?, model_ref = ?, provider_id = ?, status = ?, outline_json = ?,
			outline_approved = ?, budget_tokens = ?, used_tokens = ?, continuity_summary = ?,
			references_json = ?, artifact_ids_json = ?, current_run_id = ?, updated_at = ?
		 WHERE id = ?`,
		task.Title, task.Prompt, task.ModelRef, task.ProviderID, string(task.Status), encodeOutline(task.Outline),
		genBoolInt(task.OutlineApproved), task.BudgetTokens, task.UsedTokens,
		task.ContinuitySummary, encodeStrings(task.References), encodeStrings(task.ArtifactIDs),
		task.CurrentRunID, stamp(task.UpdatedAt), task.ID,
	); err != nil {
		return err
	}
	// Sections are committed only through UpdateGenerationSection, the
	// per-section durability boundary. Upserting them here would let a stale
	// in-memory copy overwrite a finished section.
	return tx.Commit()
}

// ExtendGenerationBudget adds delta tokens to a paused or failed task's
// budget in one atomic UPDATE (#277): budget_tokens = MIN(budget_tokens+delta,
// max), guarded by status IN ('paused','failed'). Only budget_tokens and
// updated_at are written, so a concurrent export marker, edit usage or section
// commit in other columns is never overwritten by a stale snapshot. The
// returned task is re-read from the row this UPDATE wrote, so its BudgetTokens
// equals the stored value right after the addition.
func (s *Store) ExtendGenerationBudget(ctx context.Context, taskID string, delta, maxBudget int64, updatedAt time.Time) (*domain.GenerationTask, error) {
	if delta <= 0 {
		return nil, domain.ErrInvalidArgument
	}
	if maxBudget <= 0 {
		return nil, domain.ErrInvalidArgument
	}
	var task *domain.GenerationTask
	err := withBusyRetry(ctx, 20, func() error {
		var err error
		task, err = s.extendGenerationBudgetOnce(ctx, taskID, delta, maxBudget, updatedAt)
		return err
	})
	if err != nil {
		return nil, err
	}
	return task, nil
}

func (s *Store) extendGenerationBudgetOnce(ctx context.Context, taskID string, delta, maxBudget int64, updatedAt time.Time) (*domain.GenerationTask, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	res, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET budget_tokens = MIN(budget_tokens + ?, ?), updated_at = ?
		 WHERE id = ? AND status IN (?, ?)`,
		delta, maxBudget, stamp(updatedAt), taskID,
		string(domain.GenerationPaused), string(domain.GenerationFailed),
	)
	if err != nil {
		return nil, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if n == 0 {
		// Distinguish a missing task from a task whose status does not allow
		// growing the budget, both read inside this same transaction.
		var status string
		if err := tx.QueryRowContext(ctx,
			`SELECT status FROM generation_tasks WHERE id = ?`, taskID,
		).Scan(&status); err != nil {
			if err == sql.ErrNoRows {
				return nil, domain.ErrNotFound
			}
			return nil, err
		}
		return nil, domain.ErrIllegalTransition
	}
	task, err := scanGenerationTask(tx.QueryRowContext(ctx,
		`SELECT `+generationTaskColumns+` FROM generation_tasks WHERE id = ?`, taskID))
	if err != nil {
		return nil, err
	}
	sections, err := generationSectionsTx(ctx, tx, taskID)
	if err != nil {
		return nil, err
	}
	task.Sections = sections
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return task, nil
}

// generationSectionsTx reads a task's sections inside tx so the budget
// extension returns the full task as of the UPDATE it just committed.
func generationSectionsTx(ctx context.Context, tx *sql.Tx, taskID string) ([]domain.ReportSection, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT `+generationSectionColumns+` FROM generation_sections WHERE task_id = ? ORDER BY position ASC`, taskID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]domain.ReportSection, 0)
	for rows.Next() {
		section, err := scanGenerationSection(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *section)
	}
	return out, rows.Err()
}

// GenerationProgress is the task-level derivation of one finished section.
// UsedDelta and ArtifactIDs are additive (#273): the commit adds UsedDelta to
// the stored token total and appends ArtifactIDs to the stored list inside
// the same transaction, so a snapshot taken before the provider call cannot
// erase entries another writer (e.g. an export marker) installed meanwhile.
// References and ContinuitySummary stay caller-derived values. Status and run
// ownership are never carried here; the commit guards those itself.
type GenerationProgress struct {
	UsedDelta         int64
	ArtifactIDs       []string
	References        []string
	ContinuitySummary string
}

// CommitFinishedSection marks one section done and folds its progress into the
// task in a single transaction, guarded by status = 'drafting' AND
// current_run_id = ?. A pause, cancel or resume that lands first makes this
// return ErrIllegalTransition with nothing written, so the drafting goroutine
// can stop cleanly instead of failing the run over a settled task.
func (s *Store) CommitFinishedSection(ctx context.Context, taskID, runID string, section *domain.ReportSection, progress GenerationProgress, updatedAt time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.commitFinishedSectionOnce(ctx, taskID, runID, section, progress, updatedAt)
	})
}

func (s *Store) commitFinishedSectionOnce(ctx context.Context, taskID, runID string, section *domain.ReportSection, progress GenerationProgress, updatedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var status, currentRunID, storedArtifacts string
	var storedUsedTokens int64
	if err := tx.QueryRowContext(ctx,
		`SELECT status, current_run_id, used_tokens, artifact_ids_json FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&status, &currentRunID, &storedUsedTokens, &storedArtifacts); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if domain.GenerationStatus(status) != domain.GenerationDrafting || currentRunID != runID {
		return domain.ErrIllegalTransition
	}
	var current string
	if err := tx.QueryRowContext(ctx,
		`SELECT state FROM generation_sections WHERE id = ?`, section.ID,
	).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	if !domain.SectionState(current).CanTransitionTo(section.State) {
		return domain.ErrIllegalTransition
	}
	section.UpdatedAt = updatedAt
	section.Revision++
	if _, err := tx.ExecContext(ctx, upsertGenerationSection, generationSectionArgs(*section)...); err != nil {
		return err
	}
	// Additive merge (#273): append this section's artifacts to the list
	// stored right now (skipping duplicates) and add the token delta to the
	// stored total. An export marker installed after the caller's snapshot
	// was taken therefore survives the commit.
	mergedArtifacts := decodeGenStrings(storedArtifacts)
	for _, id := range progress.ArtifactIDs {
		known := false
		for _, existing := range mergedArtifacts {
			if existing == id {
				known = true
				break
			}
		}
		if !known {
			mergedArtifacts = append(mergedArtifacts, id)
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET used_tokens = ?, continuity_summary = ?,
			references_json = ?, artifact_ids_json = ?, updated_at = ?
		 WHERE id = ?`,
		storedUsedTokens+progress.UsedDelta, progress.ContinuitySummary,
		encodeStrings(progress.References), encodeStrings(mergedArtifacts),
		stamp(updatedAt), taskID,
	); err != nil {
		return err
	}
	return tx.Commit()
}

// InstallExportMarkerIfAbsent installs the task's export marker
// ("export:<artifactID>") only when the task has none yet, in one
// transaction (#273). It returns the winning marker — the one this call
// installed, or the one a concurrent export installed first — so the loser
// can version the winner's artifact instead of returning its own orphan.
func (s *Store) InstallExportMarkerIfAbsent(ctx context.Context, taskID, marker string, updatedAt time.Time) (string, bool, error) {
	if !strings.HasPrefix(marker, generationExportMarker) || len(marker) == len(generationExportMarker) {
		return "", false, domain.ErrInvalidArgument
	}
	var winner string
	var installed bool
	err := withBusyRetry(ctx, 20, func() error {
		var err error
		winner, installed, err = s.installExportMarkerIfAbsentOnce(ctx, taskID, marker, updatedAt)
		return err
	})
	if err != nil {
		return "", false, err
	}
	return winner, installed, nil
}

func (s *Store) installExportMarkerIfAbsentOnce(ctx context.Context, taskID, marker string, updatedAt time.Time) (string, bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback()
	var storedArtifacts string
	if err := tx.QueryRowContext(ctx,
		`SELECT artifact_ids_json FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&storedArtifacts); err != nil {
		if err == sql.ErrNoRows {
			return "", false, domain.ErrNotFound
		}
		return "", false, err
	}
	mergedArtifacts := decodeGenStrings(storedArtifacts)
	for _, existing := range mergedArtifacts {
		if strings.HasPrefix(existing, generationExportMarker) {
			return existing, false, nil
		}
	}
	mergedArtifacts = append(mergedArtifacts, marker)
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET artifact_ids_json = ?, updated_at = ? WHERE id = ?`,
		encodeStrings(mergedArtifacts), stamp(updatedAt), taskID,
	); err != nil {
		return "", false, err
	}
	if err := tx.Commit(); err != nil {
		return "", false, err
	}
	return marker, true, nil
}

// StartGenerationRunTx inserts a drafting attempt's run row and moves the task
// to drafting in a single transaction (R-12). A rejected transition writes
// nothing, so no orphaned queued run is left behind.
func (s *Store) StartGenerationRunTx(ctx context.Context, run *domain.Run, taskID string, from domain.GenerationStatus, updatedAt time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.startGenerationRunTxOnce(ctx, run, taskID, from, updatedAt)
	})
}

func (s *Store) startGenerationRunTxOnce(ctx context.Context, run *domain.Run, taskID string, from domain.GenerationStatus, updatedAt time.Time) error {
	if run.ID == "" {
		return domain.ErrIllegalTransition
	}
	var approveOutline bool
	switch from {
	case domain.GenerationAwaitingOutline:
		approveOutline = true
	case domain.GenerationPaused, domain.GenerationFailed:
		// Resume path: the task is already approved.
	default:
		return domain.ErrIllegalTransition
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var currentStatus, currentRunID string
	var approved int
	if err := tx.QueryRowContext(ctx,
		`SELECT status, current_run_id, outline_approved FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&currentStatus, &currentRunID, &approved); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	durable := domain.GenerationStatus(currentStatus)
	if durable != from || !durable.CanTransitionTo(domain.GenerationDrafting) {
		return domain.ErrIllegalTransition
	}
	if approveOutline {
		if approved != 0 {
			return domain.ErrIllegalTransition
		}
	} else if approved == 0 {
		return domain.ErrIllegalTransition
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO runs(id, conversation_id, status, model_ref, harness_id, provider_id, attachments_json, started_at, finished_at, original_run_id, provider_kind)
		 VALUES(?,?,?,?,?,?,?,?,NULL,?,?)`,
		run.ID, nullableID(run.ConversationID), string(run.Status), run.ModelRef, run.ModeID, run.ProviderID, encodeAttachments(run.Attachments), stamp(run.StartedAt), nullableID(run.OriginalRunID), run.ProviderKind,
	); err != nil {
		return err
	}
	// A standalone Report run has no conversation to touch.
	if run.ConversationID != "" {
		if _, err := tx.ExecContext(ctx,
			`UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(updatedAt), run.ConversationID,
		); err != nil {
			return err
		}
	}
	set := []string{"status = ?", "updated_at = ?", "current_run_id = ?"}
	args := []any{string(domain.GenerationDrafting), stamp(updatedAt), run.ID}
	if approveOutline {
		set = append(set, "outline_approved = ?")
		args = append(args, 1)
	}
	args = append(args, taskID)
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET `+strings.Join(set, ", ")+` WHERE id = ?`, args...,
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_sections SET state = ?, updated_at = ? WHERE task_id = ? AND state = ?`,
		string(domain.SectionQueued), stamp(updatedAt), taskID, string(domain.SectionDrafting),
	); err != nil {
		return err
	}
	return tx.Commit()
}

// UpdateGenerationStatus persists a task status change only when the durable
// state allows the from -> to edge. The caller's "from" is an optimistic token:
// a second writer still holding an older state is rejected.
func (s *Store) UpdateGenerationStatus(ctx context.Context, taskID string, from, to domain.GenerationStatus, updatedAt time.Time) error {
	return s.transitionGeneration(ctx, taskID, generationTransition{
		from: from, to: to, updatedAt: updatedAt,
	})
}

// ApproveGenerationOutline records approval, the owning run and the drafting
// status in one transaction. Drafting is impossible without approval.
func (s *Store) ApproveGenerationOutline(ctx context.Context, taskID, runID string, updatedAt time.Time) error {
	if runID == "" {
		return domain.ErrIllegalTransition
	}
	return s.transitionGeneration(ctx, taskID, generationTransition{
		from: domain.GenerationAwaitingOutline, to: domain.GenerationDrafting,
		updatedAt: updatedAt, runID: &runID, approveOutline: true,
	})
}

// SettleGenerationTask pauses, cancels or fails a task and returns its in-flight
// section to queued atomically. expectedRunID ties the write to the run the
// caller saw, so an abandoned goroutine cannot settle a newer run's task.
func (s *Store) SettleGenerationTask(ctx context.Context, taskID string, from, to domain.GenerationStatus, expectedRunID string, updatedAt time.Time) error {
	if from == domain.GenerationDrafting && expectedRunID == "" {
		return domain.ErrIllegalTransition
	}
	if to != domain.GenerationPaused && to != domain.GenerationCancelled && to != domain.GenerationFailed {
		return domain.ErrIllegalTransition
	}
	return s.transitionGeneration(ctx, taskID, generationTransition{
		from: from, to: to, updatedAt: updatedAt,
		expectedRunID: expectedRunID, resetDrafting: true,
	})
}

// ResumeGenerationRun restarts a settled task with a new run. The drafting
// sections are reset in the same transaction, so executeGeneration reloads the
// reset instead of overwriting it from an in-memory copy.
func (s *Store) ResumeGenerationRun(ctx context.Context, taskID string, from domain.GenerationStatus, runID string, updatedAt time.Time) error {
	if from != domain.GenerationPaused && from != domain.GenerationFailed {
		return domain.ErrIllegalTransition
	}
	if runID == "" {
		return domain.ErrIllegalTransition
	}
	return s.transitionGeneration(ctx, taskID, generationTransition{
		from: from, to: domain.GenerationDrafting, updatedAt: updatedAt,
		runID: &runID, resetDrafting: true,
	})
}

// CompleteGenerationTask marks a task completed only when every section is
// finished. Completion can happen from drafting or from a settled task whose
// last section survived a crash or failure.
func (s *Store) CompleteGenerationTask(ctx context.Context, taskID string, from domain.GenerationStatus, updatedAt time.Time) error {
	return s.transitionGeneration(ctx, taskID, generationTransition{
		from: from, to: domain.GenerationCompleted, updatedAt: updatedAt,
		requireFinished: true,
	})
}

// CompleteGenerationTaskForRun is the run-owned completion write (#271): the
// task must still be drafting under runID, checked inside the same
// transaction, and every section finished. A superseded run cannot complete
// its successor's task. The unguarded CompleteGenerationTask above remains
// for the no-run caller in beginGenerationRun, which finishes a settled task
// whose sections are all done before any run exists.
func (s *Store) CompleteGenerationTaskForRun(ctx context.Context, taskID, runID string, from domain.GenerationStatus, updatedAt time.Time) error {
	if runID == "" || from != domain.GenerationDrafting {
		return domain.ErrIllegalTransition
	}
	return s.transitionGeneration(ctx, taskID, generationTransition{
		from: from, to: domain.GenerationCompleted, updatedAt: updatedAt,
		requireFinished: true, expectedRunID: runID,
	})
}

type generationTransition struct {
	from            domain.GenerationStatus
	to              domain.GenerationStatus
	updatedAt       time.Time
	approveOutline  bool
	runID           *string
	expectedRunID   string
	resetDrafting   bool
	requireFinished bool
}

// transitionGeneration is the single guarded write path for task status. It
// reads the durable status (and run token) inside the transaction and applies
// the derived writes with it, so the task, approval, run and section states can
// never disagree after a crash between statements.
func (s *Store) transitionGeneration(ctx context.Context, taskID string, tr generationTransition) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.transitionGenerationOnce(ctx, taskID, tr)
	})
}

func (s *Store) transitionGenerationOnce(ctx context.Context, taskID string, tr generationTransition) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var currentStatus, currentRunID string
	var approved int
	if err := tx.QueryRowContext(ctx,
		`SELECT status, current_run_id, outline_approved FROM generation_tasks WHERE id = ?`, taskID,
	).Scan(&currentStatus, &currentRunID, &approved); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	from := domain.GenerationStatus(currentStatus)
	if from != tr.from || !from.CanTransitionTo(tr.to) {
		return domain.ErrIllegalTransition
	}
	if tr.expectedRunID != "" && currentRunID != tr.expectedRunID {
		return domain.ErrIllegalTransition
	}
	if tr.to == domain.GenerationDrafting && approved == 0 && !tr.approveOutline {
		return domain.ErrIllegalTransition
	}
	if tr.approveOutline && approved != 0 {
		return domain.ErrIllegalTransition
	}
	if tr.requireFinished {
		var unfinished int
		if err := tx.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM generation_sections WHERE task_id = ? AND state NOT IN (?, ?)`,
			taskID, string(domain.SectionDone), string(domain.SectionApproved),
		).Scan(&unfinished); err != nil {
			return err
		}
		if unfinished != 0 {
			return domain.ErrIllegalTransition
		}
	}

	set := []string{"status = ?", "updated_at = ?"}
	args := []any{string(tr.to), stamp(tr.updatedAt)}
	if tr.approveOutline {
		set = append(set, "outline_approved = ?")
		args = append(args, 1)
	}
	if tr.runID != nil {
		set = append(set, "current_run_id = ?")
		args = append(args, *tr.runID)
	}
	args = append(args, taskID)
	if _, err := tx.ExecContext(ctx,
		`UPDATE generation_tasks SET `+strings.Join(set, ", ")+` WHERE id = ?`, args...,
	); err != nil {
		return err
	}
	if tr.resetDrafting {
		if _, err := tx.ExecContext(ctx,
			`UPDATE generation_sections SET state = ?, updated_at = ? WHERE task_id = ? AND state = ?`,
			string(domain.SectionQueued), stamp(tr.updatedAt), taskID, string(domain.SectionDrafting),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}
