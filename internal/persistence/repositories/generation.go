package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

// This file owns all SQL for ticket #86's generation tasks and sections. The
// report is stored beside canonical history but never rewrites it, and every
// finished section is committed on its own before the next one is drafted.

const generationTaskColumns = `id, conversation_id, title, prompt, model_ref, provider_id, status, outline_json,
	outline_approved, budget_tokens, used_tokens, continuity_summary, references_json,
	artifact_ids_json, current_run_id, created_at, updated_at`

const generationSectionColumns = `id, task_id, outline_id, position, title, requirements,
	state, content, artifact_id, version, created_at, updated_at`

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
		`INSERT INTO generation_tasks(`+generationTaskColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		task.ID, task.ConversationID, task.Title, task.Prompt, task.ModelRef, task.ProviderID, string(task.Status),
		encodeOutline(task.Outline), genBoolInt(task.OutlineApproved),
		task.BudgetTokens, task.UsedTokens, task.ContinuitySummary,
		encodeStrings(task.References), encodeStrings(task.ArtifactIDs), task.CurrentRunID,
		stamp(task.CreatedAt), stamp(task.UpdatedAt),
	); err != nil {
		return err
	}
	for _, section := range task.Sections {
		if err := insertGenerationSection(ctx, tx, section); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(touchedAt), task.ConversationID,
	); err != nil {
		return err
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
		`INSERT INTO generation_sections(`+generationSectionColumns+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		section.ID, section.TaskID, section.OutlineID, section.Position, section.Title,
		section.Requirements, string(section.State), section.Content, section.ArtifactID,
		section.Version, stamp(section.CreatedAt), stamp(section.UpdatedAt))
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
	var approved int
	if err := row.Scan(&task.ID, &task.ConversationID, &task.Title, &task.Prompt, &task.ModelRef, &task.ProviderID, &status,
		&outline, &approved, &task.BudgetTokens, &task.UsedTokens, &task.ContinuitySummary,
		&references, &artifacts, &task.CurrentRunID, &created, &updated); err != nil {
		return nil, err
	}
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
		&section.Version, &created, &updated); err != nil {
		return nil, err
	}
	section.State = domain.SectionState(state)
	section.CreatedAt, section.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &section, nil
}

func (s *Store) ListGenerationTasks(ctx context.Context, conversationID string) ([]domain.GenerationTask, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id FROM generation_tasks WHERE conversation_id = ? ORDER BY rowid ASC`, conversationID)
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
	VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
	ON CONFLICT(id) DO UPDATE SET
		task_id = excluded.task_id, outline_id = excluded.outline_id,
		position = excluded.position, title = excluded.title,
		requirements = excluded.requirements, state = excluded.state,
		content = excluded.content, artifact_id = excluded.artifact_id,
		version = excluded.version, updated_at = excluded.updated_at`

func generationSectionArgs(section domain.ReportSection) []any {
	return []any{
		section.ID, section.TaskID, section.OutlineID, section.Position, section.Title,
		section.Requirements, string(section.State), section.Content, section.ArtifactID,
		section.Version, stamp(section.CreatedAt), stamp(section.UpdatedAt),
	}
}

// UpdateGenerationSection commits one finished section. This is the durability
// boundary: the next section is only drafted after this call returns.
func (s *Store) UpdateGenerationSection(ctx context.Context, section *domain.ReportSection) error {
	_, err := s.db.ExecContext(ctx, upsertGenerationSection, generationSectionArgs(*section)...)
	return err
}

// UpdateGenerationTask persists task-level progress: status, budget usage, the
// continuity summary, artifact references and the owning run.
func (s *Store) UpdateGenerationTask(ctx context.Context, task *domain.GenerationTask) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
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
