package repositories

import (
	"context"
	"database/sql"
	"regexp"

	"github.com/amaldevice/sasmita/internal/domain"
)

// ConversationDeletion is the file cleanup the caller still owes after a
// conversation has been deleted. SQLite owns the rows; the artifact and media
// stores own the bytes, so only IDs that may be removed from disk are returned.
type ConversationDeletion struct {
	ArtifactIDs []string
	MediaIDs    []string
}

// artifactRefPattern matches the opaque artifact IDs used by canonical history
// and run events. IDs outside this shape are never turned into file paths.
var artifactRefPattern = regexp.MustCompile(`artifact://([a-z0-9]{1,128})`)

// DeleteConversation removes one conversation and everything it owns in a
// single transaction. Messages, runs, run events, usage, media and generation
// rows follow the conversation through existing ON DELETE CASCADE foreign keys;
// approvals, checkpoints and the project-scoped artifact mirror need explicit
// deletes. A media ID or artifact still referenced by another conversation is
// kept and, for media, handed to that conversation before the cascade runs.
func (s *Store) DeleteConversation(ctx context.Context, id string) (ConversationDeletion, error) {
	var cleanup ConversationDeletion
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return cleanup, err
	}
	defer tx.Rollback()

	var exists int
	err = tx.QueryRowContext(ctx, `SELECT 1 FROM conversations WHERE id = ?`, id).Scan(&exists)
	if err == sql.ErrNoRows {
		return cleanup, domain.ErrNotFound
	}
	if err != nil {
		return cleanup, err
	}

	ownedArtifacts, err := s.referencedArtifacts(ctx, tx, id, false)
	if err != nil {
		return cleanup, err
	}
	otherArtifacts, err := s.referencedArtifacts(ctx, tx, id, true)
	if err != nil {
		return cleanup, err
	}
	for artifactID := range ownedArtifacts {
		// Only mirrored artifacts are owned files. Refs such as
		// artifact://runtime/... are not artifacts and must not reach the disk.
		var mirrored int
		err := tx.QueryRowContext(ctx, `SELECT 1 FROM artifacts WHERE id = ?`, artifactID).Scan(&mirrored)
		if err == sql.ErrNoRows {
			continue
		}
		if err != nil {
			return cleanup, err
		}
		if otherArtifacts[artifactID] {
			continue
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM artifact_versions WHERE artifact_id = ?`, artifactID); err != nil {
			return cleanup, err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM artifacts WHERE id = ?`, artifactID); err != nil {
			return cleanup, err
		}
		cleanup.ArtifactIDs = append(cleanup.ArtifactIDs, artifactID)
	}

	media, err := s.listMediaInTx(ctx, tx, id)
	if err != nil {
		return cleanup, err
	}
	for _, item := range media {
		owner, shared, err := s.mediaOwnerElsewhere(ctx, tx, item.ID, id)
		if err != nil {
			return cleanup, err
		}
		if shared {
			if _, err := tx.ExecContext(ctx,
				`UPDATE media_items SET conversation_id = ? WHERE id = ?`, owner, item.ID); err != nil {
				return cleanup, err
			}
			continue
		}
		cleanup.MediaIDs = append(cleanup.MediaIDs, item.ID)
	}

	// Checkpoints are keyed by run ID (and by "approval."+runID), not by a
	// conversation foreign key, so they must be removed before their run.
	runRows, err := tx.QueryContext(ctx, `SELECT id FROM runs WHERE conversation_id = ?`, id)
	if err != nil {
		return cleanup, err
	}
	var runIDs []string
	for runRows.Next() {
		var runID string
		if err := runRows.Scan(&runID); err != nil {
			runRows.Close()
			return cleanup, err
		}
		runIDs = append(runIDs, runID)
	}
	err = runRows.Err()
	runRows.Close()
	if err != nil {
		return cleanup, err
	}
	for _, runID := range runIDs {
		for _, key := range []string{runID, "approval." + runID} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM checkpoints WHERE id = ?`, key); err != nil {
				return cleanup, err
			}
		}
	}

	// Approvals have foreign keys without ON DELETE CASCADE (migration 010).
	if _, err := tx.ExecContext(ctx, `DELETE FROM approvals WHERE conversation_id = ?`, id); err != nil {
		return cleanup, err
	}
	// FTS triggers normally follow the message cascade; the explicit delete
	// keeps search in step even on databases created before those triggers.
	if _, err := tx.ExecContext(ctx, `DELETE FROM conversation_fts WHERE conversation_id = ?`, id); err != nil {
		return cleanup, err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM conversations WHERE id = ?`, id); err != nil {
		return cleanup, err
	}
	return cleanup, tx.Commit()
}

// referencedArtifacts collects artifact IDs from the conversation's canonical
// history, its run events and its generation tasks. Passing other=true asks
// for references from every other conversation instead, which keeps shared
// artifacts alive.
func (s *Store) referencedArtifacts(ctx context.Context, tx *sql.Tx, conversationID string, other bool) (map[string]bool, error) {
	op := "="
	if other {
		op = "<>"
	}
	queries := []string{
		`SELECT content_json FROM messages WHERE conversation_id ` + op + ` ?`,
		`SELECT e.payload_json FROM run_events e
		 JOIN runs r ON r.id = e.run_id WHERE r.conversation_id ` + op + ` ?`,
		`SELECT artifact_ids_json FROM generation_tasks WHERE conversation_id ` + op + ` ?`,
		`SELECT s.artifact_id FROM generation_sections s
		 JOIN generation_tasks t ON t.id = s.task_id WHERE t.conversation_id ` + op + ` ?`,
	}
	out := make(map[string]bool)
	for _, query := range queries {
		rows, err := tx.QueryContext(ctx, query, conversationID)
		if err != nil {
			return nil, err
		}
		err = scanArtifactRefs(rows, out)
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func scanArtifactRefs(rows *sql.Rows, out map[string]bool) error {
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		for _, match := range artifactRefPattern.FindAllStringSubmatch(raw, -1) {
			out[match[1]] = true
		}
	}
	return rows.Err()
}

func (s *Store) listMediaInTx(ctx context.Context, tx *sql.Tx, conversationID string) ([]domain.MediaItem, error) {
	rows, err := tx.QueryContext(ctx,
		`SELECT `+mediaColumns+` FROM media_items WHERE conversation_id = ?`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []domain.MediaItem
	for rows.Next() {
		item, err := scanMedia(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *item)
	}
	return out, rows.Err()
}

// mediaOwnerElsewhere finds another conversation whose canonical history still
// references a content-addressed media ID. Media IDs are hex hashes, so the
// LIKE pattern needs no wildcard escaping.
func (s *Store) mediaOwnerElsewhere(ctx context.Context, tx *sql.Tx, mediaID, conversationID string) (string, bool, error) {
	var owner string
	err := tx.QueryRowContext(ctx, `SELECT conversation_id FROM messages
		WHERE conversation_id <> ? AND content_json LIKE ? LIMIT 1`,
		conversationID, `%"mediaId":"`+mediaID+`"%`).Scan(&owner)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return owner, true, nil
}
