// Package repositories owns all SQL for the v1 core tables. Application
// services depend on Store, never on database/sql directly.
//
// The columns active_harness_id / harness_id keep their 001_init.sql names for
// on-disk compatibility; the domain and wire vocabulary is Mode (GLOSSARY.md).
package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/amaldevice/sasmita/internal/domain"
	"github.com/amaldevice/sasmita/internal/model"
)

type Store struct {
	db *sql.DB
}

func New(db *sql.DB) *Store {
	return &Store{db: db}
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339Nano) }

func parseStamp(s string) time.Time {
	t, _ := time.Parse(time.RFC3339Nano, s)
	return t
}

func (s *Store) CreateProject(ctx context.Context, p *domain.Project) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects(id, name, root_uri, instructions, created_at, updated_at) VALUES(?,?,?,?,?,?)`,
		p.ID, p.Name, p.RootURI, p.Instructions, stamp(p.CreatedAt), stamp(p.UpdatedAt))
	return err
}

func (s *Store) CreateConversation(ctx context.Context, c *domain.Conversation) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO conversations(id, project_id, title, active_harness_id, created_at, updated_at)
		 VALUES(?,?,?,?,?,?)`,
		c.ID, c.ProjectID, c.Title, c.ActiveModeID, stamp(c.CreatedAt), stamp(c.UpdatedAt))
	return err
}

func (s *Store) GetConversation(ctx context.Context, id string) (*domain.Conversation, error) {
	var c domain.Conversation
	var created, updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, project_id, title, active_harness_id, created_at, updated_at
		 FROM conversations WHERE id = ?`, id,
	).Scan(&c.ID, &c.ProjectID, &c.Title, &c.ActiveModeID, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.CreatedAt, c.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &c, nil
}

// ListConversations uses keyset pagination. The cursor is the last row's
// updated_at and id, so ordering and the next cursor are stable.
func (s *Store) ListConversations(ctx context.Context, projectID, cursor string, limit int) ([]domain.Conversation, string, error) {
	return s.listPage(ctx, cursor, limit, `project_id = ?`, projectID)
}

// ListRecentConversations is the sidebar's cross-project "recent" view.
func (s *Store) ListRecentConversations(ctx context.Context, cursor string, limit int) ([]domain.Conversation, string, error) {
	return s.listPage(ctx, cursor, limit, "", nil)
}

func (s *Store) listPage(ctx context.Context, cursor string, limit int, where string, whereArg any) ([]domain.Conversation, string, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	query := `SELECT id, project_id, title, active_harness_id, created_at, updated_at FROM conversations`
	args := []any{}
	if where != "" {
		query += ` WHERE ` + where
		args = append(args, whereArg)
	}
	if parts := strings.SplitN(cursor, "|", 2); len(parts) == 2 {
		if where == "" {
			query += ` WHERE (updated_at < ? OR (updated_at = ? AND id < ?))`
		} else {
			query += ` AND (updated_at < ? OR (updated_at = ? AND id < ?))`
		}
		args = append(args, parts[0], parts[0], parts[1])
	}
	query += ` ORDER BY updated_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	var out []domain.Conversation
	for rows.Next() {
		var c domain.Conversation
		var created, updated string
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Title, &c.ActiveModeID, &created, &updated); err != nil {
			return nil, "", err
		}
		c.CreatedAt, c.UpdatedAt = parseStamp(created), parseStamp(updated)
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		last := out[len(out)-1]
		next = stamp(last.UpdatedAt) + "|" + last.ID
	}
	return out, next, nil
}

func (s *Store) TouchConversation(ctx context.Context, id string, at time.Time) error {
	_, err := s.db.ExecContext(ctx, `UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(at), id)
	return err
}

func (s *Store) AddMessage(ctx context.Context, m *domain.Message) error {
	content, err := model.MarshalDeterministic(m.Content)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO messages(id, conversation_id, role, content_json, created_at, run_id) VALUES(?,?,?,?,?,?)`,
		m.ID, m.ConversationID, string(m.Role), string(content), stamp(m.CreatedAt), nullableID(m.RunID))
	return err
}

// ListMessages returns messages in canonical (append) order. When limit > 0,
// the most recent `limit` messages are kept, still in append order.
func (s *Store) ListMessages(ctx context.Context, conversationID string, limit int) ([]domain.Message, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, conversation_id, role, content_json, created_at, run_id
		 FROM messages WHERE conversation_id = ? ORDER BY rowid ASC`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.Message
	for rows.Next() {
		var m domain.Message
		var raw, created string
		var runID sql.NullString
		if err := rows.Scan(&m.ID, &m.ConversationID, (*string)(&m.Role), &raw, &created, &runID); err != nil {
			return nil, err
		}
		if runID.Valid {
			m.RunID = runID.String
		}
		if err := json.Unmarshal([]byte(raw), &m.Content); err != nil {
			return nil, fmt.Errorf("message %s content: %w", m.ID, err)
		}
		m.CreatedAt = parseStamp(created)
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if limit > 0 && len(out) > limit {
		out = out[len(out)-limit:]
	}
	return out, nil
}

func (s *Store) CreateRun(ctx context.Context, r *domain.Run) error {
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO runs(id, conversation_id, status, model_ref, harness_id, provider_id, attachments_json, started_at, finished_at, original_run_id, provider_kind)
		 VALUES(?,?,?,?,?,?,?,?,NULL,?,?)`,
		r.ID, r.ConversationID, string(r.Status), r.ModelRef, r.ModeID, r.ProviderID, encodeAttachments(r.Attachments), stamp(r.StartedAt), nullableID(r.OriginalRunID), r.ProviderKind)
	return err
}

func nullableID(id string) any {
	if id == "" {
		return nil
	}
	return id
}

func encodeAttachments(paths []string) string {
	if paths == nil {
		paths = []string{}
	}
	raw, _ := model.MarshalDeterministic(paths)
	return string(raw)
}

func decodeAttachments(raw string) []string {
	var paths []string
	_ = json.Unmarshal([]byte(raw), &paths)
	return paths
}

// UpdateRunStatus persists a transition only when TAD §8.3 allows it. A
// terminal or recovered/interrupted state is never overwritten silently.
func (s *Store) UpdateRunStatus(ctx context.Context, runID string, status domain.RunStatus, finishedAt *time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.updateRunStatusOnce(ctx, runID, status, finishedAt)
	})
}

func (s *Store) updateRunStatusOnce(ctx context.Context, runID string, status domain.RunStatus, finishedAt *time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var current string
	if err := tx.QueryRowContext(ctx, `SELECT status FROM runs WHERE id = ?`, runID).Scan(&current); err != nil {
		if err == sql.ErrNoRows {
			return domain.ErrNotFound
		}
		return err
	}
	from := domain.RunStatus(current)
	if from.Terminal() || from == domain.RunInterrupted {
		return domain.ErrTerminalRun
	}
	if !from.CanTransitionTo(status) {
		return domain.ErrIllegalTransition
	}
	var finished any
	if finishedAt != nil {
		finished = stamp(*finishedAt)
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE runs SET status = ?, finished_at = ? WHERE id = ?`,
		string(status), finished, runID); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) GetRun(ctx context.Context, id string) (*domain.Run, error) {
	var r domain.Run
	var status, started, attachments string
	var finished sql.NullString
	var original sql.NullString
	var conversation sql.NullString
	err := s.db.QueryRowContext(ctx,
		`SELECT id, conversation_id, status, model_ref, harness_id, provider_id, attachments_json, started_at, finished_at, original_run_id, provider_kind
		 FROM runs WHERE id = ?`, id,
	).Scan(&r.ID, &conversation, &status, &r.ModelRef, &r.ModeID, &r.ProviderID, &attachments, &started, &finished, &original, &r.ProviderKind)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	r.ConversationID = conversation.String
	r.Status, r.StartedAt = domain.RunStatus(status), parseStamp(started)
	r.Attachments = decodeAttachments(attachments)
	if finished.Valid {
		t := parseStamp(finished.String)
		r.FinishedAt = &t
	}
	if original.Valid {
		r.OriginalRunID = original.String
	}
	return &r, nil
}

// AppendRunEvent assigns the next monotonic sequence number inside a
// transaction and returns the fully populated event for immediate IPC delivery.
func (s *Store) AppendRunEvent(ctx context.Context, runID, eventType string, payload json.RawMessage) (domain.RunEvent, error) {
	var out domain.RunEvent
	err := withBusyRetry(ctx, 20, func() error {
		ev, err := s.appendRunEventOnce(ctx, runID, eventType, payload)
		if err == nil {
			out = ev
		}
		return err
	})
	return out, err
}

func (s *Store) appendRunEventOnce(ctx context.Context, runID, eventType string, payload json.RawMessage) (domain.RunEvent, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.RunEvent{}, err
	}
	var seq uint64
	if err := tx.QueryRowContext(ctx,
		`SELECT COALESCE(MAX(seq), 0) + 1 FROM run_events WHERE run_id = ?`, runID,
	).Scan(&seq); err != nil {
		tx.Rollback()
		return domain.RunEvent{}, err
	}
	now := time.Now().UTC()
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO run_events(run_id, seq, event_type, payload_json, created_at) VALUES(?,?,?,?,?)`,
		runID, seq, eventType, string(payload), stamp(now),
	); err != nil {
		tx.Rollback()
		return domain.RunEvent{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.RunEvent{}, err
	}
	return domain.RunEvent{RunID: runID, Seq: seq, Type: eventType, Timestamp: now, Payload: payload}, nil
}

func (s *Store) ListRunEvents(ctx context.Context, runID string) ([]domain.RunEvent, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT run_id, seq, event_type, payload_json, created_at
		 FROM run_events WHERE run_id = ? ORDER BY seq ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.RunEvent
	for rows.Next() {
		var ev domain.RunEvent
		var typ, payload, created string
		if err := rows.Scan(&ev.RunID, &ev.Seq, &typ, &payload, &created); err != nil {
			return nil, err
		}
		ev.Type, ev.Payload, ev.Timestamp = typ, json.RawMessage(payload), parseStamp(created)
		out = append(out, ev)
	}
	return out, rows.Err()
}

func (s *Store) AddUsage(ctx context.Context, runID string, u domain.Usage) error {
	return insertUsage(ctx, s.db, runID, u)
}

type usageExecutor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func insertUsage(ctx context.Context, ex usageExecutor, runID string, u domain.Usage) error {
	estimated := 0
	if u.Estimated {
		estimated = 1
	}
	_, err := ex.ExecContext(ctx,
		`INSERT INTO usage_records(run_id, provider_id, model_id, input_tokens, output_tokens,
		     cache_read_tokens, cache_write_tokens, uncached_tokens, estimated, cost_estimate,
		     ttft_ms, generation_ms)
		 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
		runID, u.ProviderID, u.ModelID, u.InputTokens, u.OutputTokens,
		u.CacheReadTokens, u.CacheWriteTokens, u.UncachedTokens, estimated, u.CostEstimate,
		u.TTFTMs, u.GenerationMs)
	return err
}

// CommitTurnTx atomically persists one completed native Turn (#228): the
// assistant tool-call message, the user tool-result message, and that
// Turn's usage row land together or not at all. A nil message or usage is
// skipped; callers pass exactly the assistant/results pair a completed Turn
// produced.
//
// Replay-safe (finding 2): callers derive deterministic message IDs from the
// root run plus the turn's call identity, so a crash between the emit and
// the checkpoint clear replays into this function with the same IDs. When
// every non-nil message already exists the commit is a conflict-ignore
// no-op (usage is NOT counted twice); when only part of the pair exists the
// commit fails rather than silently assuming a half-written turn.
func (s *Store) CommitTurnTx(ctx context.Context, assistant, result *domain.Message, usage *domain.Usage, runID string) error {
	if assistant != nil && result != nil && assistant.ID == result.ID {
		return fmt.Errorf("commit turn: assistant and result share message id %q", assistant.ID)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	pair := []*domain.Message{assistant, result}
	existing := 0
	for _, m := range pair {
		if m == nil {
			continue
		}
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE id = ?`, m.ID).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			existing++
		}
	}
	if existing > 0 {
		present := 0
		for _, m := range pair {
			if m != nil {
				present++
			}
		}
		if existing == present {
			return tx.Commit() // replay of a fully committed turn: no-op
		}
		return fmt.Errorf("commit turn: partial replay (%d of %d messages already stored)", existing, present)
	}
	for _, m := range pair {
		if m == nil {
			continue
		}
		content, err := model.MarshalDeterministic(m.Content)
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO messages(id, conversation_id, role, content_json, created_at, run_id) VALUES(?,?,?,?,?,?)`,
			m.ID, m.ConversationID, string(m.Role), string(content), stamp(m.CreatedAt), nullableID(m.RunID)); err != nil {
			return err
		}
	}
	if usage != nil {
		if err := insertUsage(ctx, tx, runID, *usage); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// StartRunTx persists the run record and the user message atomically, before
// any remote request is made (TAD §20).
func (s *Store) StartRunTx(ctx context.Context, run *domain.Run, msg *domain.Message, touchedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	content, err := model.MarshalDeterministic(msg.Content)
	if err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO runs(id, conversation_id, status, model_ref, harness_id, provider_id, attachments_json, started_at, finished_at, original_run_id, provider_kind)
		 VALUES(?,?,?,?,?,?,?,?,NULL,?,?)`,
		run.ID, run.ConversationID, string(run.Status), run.ModelRef, run.ModeID, run.ProviderID, encodeAttachments(run.Attachments), stamp(run.StartedAt), nullableID(run.OriginalRunID), run.ProviderKind,
	); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO messages(id, conversation_id, role, content_json, created_at) VALUES(?,?,?,?,?)`,
		msg.ID, msg.ConversationID, string(msg.Role), string(content), stamp(msg.CreatedAt),
	); err != nil {
		tx.Rollback()
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(touchedAt), run.ConversationID,
	); err != nil {
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

func (s *Store) ListRuns(ctx context.Context, conversationID string) ([]domain.Run, error) {
	return s.queryRuns(ctx,
		`SELECT id, conversation_id, status, model_ref, harness_id, provider_id, attachments_json, started_at, finished_at, original_run_id, provider_kind
		 FROM runs WHERE conversation_id = ? ORDER BY rowid ASC`, conversationID)
}

// ListActiveRuns returns every run that can still do work; startup recovery
// turns these into interrupted runs when their process is gone.
func (s *Store) ListActiveRuns(ctx context.Context) ([]domain.Run, error) {
	active := domain.ActiveStatuses()
	args := make([]any, len(active))
	placeholders := make([]string, len(active))
	for i, status := range active {
		args[i] = string(status)
		placeholders[i] = "?"
	}
	return s.queryRuns(ctx,
		`SELECT id, conversation_id, status, model_ref, harness_id, provider_id, attachments_json, started_at, finished_at, original_run_id, provider_kind
		 FROM runs WHERE status IN (`+strings.Join(placeholders, ",")+`) ORDER BY rowid ASC`, args...)
}

func (s *Store) queryRuns(ctx context.Context, query string, args ...any) ([]domain.Run, error) {
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Run
	for rows.Next() {
		var r domain.Run
		var status, started, attachments string
		var finished, original, conversation sql.NullString
		if err := rows.Scan(&r.ID, &conversation, &status, &r.ModelRef, &r.ModeID, &r.ProviderID, &attachments, &started, &finished, &original, &r.ProviderKind); err != nil {
			return nil, err
		}
		r.ConversationID = conversation.String
		r.Status, r.StartedAt = domain.RunStatus(status), parseStamp(started)
		r.Attachments = decodeAttachments(attachments)
		if finished.Valid {
			t := parseStamp(finished.String)
			r.FinishedAt = &t
		}
		if original.Valid {
			r.OriginalRunID = original.String
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// StartRetryTx starts a new attempt tied to an original run without appending
// the user message again: the original turn stays canonical (TAD §8.3).
//
// When the attempt names an origin run, the guard runs in the same
// transaction as the INSERT (#275, following StartGenerationRunTx): the
// origin must still be interrupted and must have no other active attempt, so
// at most one attempt per origin is ever active and a rejected resume stores
// no run row. Attempts are one level deep in practice (the checkpoint
// identity), so an active sibling pointing at the origin's parent also
// blocks. A run without an origin keeps the legacy unconditional insert.
func (s *Store) StartRetryTx(ctx context.Context, run *domain.Run, touchedAt time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.startRetryTxOnce(ctx, run, touchedAt)
	})
}

func (s *Store) startRetryTxOnce(ctx context.Context, run *domain.Run, touchedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if run.OriginalRunID != "" {
		var originStatus, originParent string
		if err := tx.QueryRowContext(ctx,
			`SELECT status, COALESCE(original_run_id, '') FROM runs WHERE id = ?`, run.OriginalRunID,
		).Scan(&originStatus, &originParent); err != nil {
			if err == sql.ErrNoRows {
				return domain.ErrNotFound
			}
			return err
		}
		if domain.RunStatus(originStatus) != domain.RunInterrupted {
			return domain.ErrIllegalTransition
		}
		rootID := run.OriginalRunID
		if originParent != "" {
			rootID = originParent
		}
		active := domain.ActiveStatuses()
		placeholders := make([]string, len(active))
		args := make([]any, 0, len(active)+2)
		for i, status := range active {
			placeholders[i] = "?"
			args = append(args, string(status))
		}
		args = append(args, run.OriginalRunID, rootID)
		var hasActive bool
		if err := tx.QueryRowContext(ctx,
			`SELECT EXISTS(SELECT 1 FROM runs WHERE status IN (`+strings.Join(placeholders, ",")+`) AND original_run_id IN (?, ?))`,
			args...,
		).Scan(&hasActive); err != nil {
			return err
		}
		if hasActive {
			return domain.ErrActiveAttempt
		}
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
			`UPDATE conversations SET updated_at = ? WHERE id = ?`, stamp(touchedAt), run.ConversationID,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ftsQuery turns free-form user input into a safe FTS5 MATCH expression. Each
// token is quoted (so punctuation cannot be read as FTS syntax) and made a
// prefix, so "conv" matches "conversation" in either Indonesian or English.
func ftsQuery(raw string) string {
	tokens := strings.FieldsFunc(raw, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	terms := make([]string, 0, len(tokens))
	for _, token := range tokens {
		quoted := `"` + strings.ReplaceAll(token, `"`, `""`) + `"*`
		terms = append(terms, quoted)
	}
	return strings.Join(terms, " AND ")
}

// SearchConversations ranks hits across titles and message text. One
// conversation may have several FTS rows, so results are de-duplicated keeping
// the best (lowest bm25) rank first.
func (s *Store) SearchConversations(ctx context.Context, raw string, limit int) ([]domain.SearchResult, error) {
	match := ftsQuery(raw)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT f.conversation_id, c.title, c.project_id, bm25(conversation_fts) AS rank,
		       snippet(conversation_fts, 3, '', '', '…', 12) AS snippet
		FROM conversation_fts AS f
		JOIN conversations AS c ON c.id = f.conversation_id
		WHERE conversation_fts MATCH ?
		ORDER BY rank
		LIMIT ?`, match, limit*4)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.SearchResult
	seen := make(map[string]bool)
	for rows.Next() {
		var r domain.SearchResult
		var rank float64
		if err := rows.Scan(&r.ConversationID, &r.Title, &r.ProjectID, &rank, &r.Snippet); err != nil {
			return nil, err
		}
		if seen[r.ConversationID] {
			continue
		}
		seen[r.ConversationID] = true
		out = append(out, r)
		if len(out) >= limit {
			break
		}
	}
	return out, rows.Err()
}

func (s *Store) RenameConversation(ctx context.Context, id, title string, at time.Time) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE conversations SET title = ?, updated_at = ? WHERE id = ?`, title, stamp(at), id)
	if err != nil {
		return err
	}
	return changed(res)
}

func (s *Store) MoveConversation(ctx context.Context, id, projectID string, at time.Time) error {
	res, err := s.db.ExecContext(ctx,
		`UPDATE conversations SET project_id = ?, updated_at = ? WHERE id = ?`, projectID, stamp(at), id)
	if err != nil {
		return err
	}
	return changed(res)
}

// GetProject resolves the workspace root for a conversation's project. The
// no-project sentinel has an empty root_uri and therefore grants no folder.
func (s *Store) GetProject(ctx context.Context, id string) (*domain.Project, error) {
	var p domain.Project
	var created, updated string
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, root_uri, instructions, created_at, updated_at FROM projects WHERE id = ?`, id,
	).Scan(&p.ID, &p.Name, &p.RootURI, &p.Instructions, &created, &updated)
	if err == sql.ErrNoRows {
		return nil, domain.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	p.CreatedAt, p.UpdatedAt = parseStamp(created), parseStamp(updated)
	return &p, nil
}

// UpdateProject renames a project and replaces its instructions and root URI.
// An empty root URI means the project has no folder.
func (s *Store) UpdateProject(ctx context.Context, id, name, rootURI, instructions string, at time.Time) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.ErrInvalidArgument
	}
	res, err := s.db.ExecContext(ctx,
		`UPDATE projects SET name = ?, root_uri = ?, instructions = ?, updated_at = ? WHERE id = ?`,
		name, rootURI, instructions, stamp(at), id)
	if err != nil {
		return err
	}
	return changed(res)
}

// CountProjectConversations reports how many chats belong to a project. The
// project list uses it for the workspace cards (#178).
func (s *Store) CountProjectConversations(ctx context.Context, projectID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM conversations WHERE project_id = ?`, projectID).Scan(&n)
	return n, err
}

// CountProjectDocuments reports how many reference documents a project holds.
func (s *Store) CountProjectDocuments(ctx context.Context, projectID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM project_documents WHERE project_id = ?`, projectID).Scan(&n)
	return n, err
}

// ListProjects omits the internal no-project sentinel row.
func (s *Store) ListProjects(ctx context.Context) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, name, root_uri, instructions, created_at, updated_at
		 FROM projects WHERE id <> '' ORDER BY name COLLATE NOCASE, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Project
	for rows.Next() {
		var p domain.Project
		var created, updated string
		if err := rows.Scan(&p.ID, &p.Name, &p.RootURI, &p.Instructions, &created, &updated); err != nil {
			return nil, err
		}
		p.CreatedAt, p.UpdatedAt = parseStamp(created), parseStamp(updated)
		out = append(out, p)
	}
	return out, rows.Err()
}

func changed(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return domain.ErrNotFound
	}
	return nil
}

func (s *Store) ListUsage(ctx context.Context, runID string) ([]domain.Usage, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT provider_id, model_id, input_tokens, output_tokens, cache_read_tokens,
		     cache_write_tokens, uncached_tokens, estimated, cost_estimate, ttft_ms, generation_ms
		 FROM usage_records WHERE run_id = ? ORDER BY id ASC`, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.Usage
	for rows.Next() {
		var u domain.Usage
		var estimated int
		if err := rows.Scan(&u.ProviderID, &u.ModelID, &u.InputTokens, &u.OutputTokens,
			&u.CacheReadTokens, &u.CacheWriteTokens, &u.UncachedTokens, &estimated, &u.CostEstimate,
			&u.TTFTMs, &u.GenerationMs); err != nil {
			return nil, err
		}
		u.Estimated = estimated != 0
		out = append(out, u)
	}
	return out, rows.Err()
}
