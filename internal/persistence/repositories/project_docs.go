package repositories

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/amaldevice/sasmita/internal/domain"
)

// This file owns Project Knowledge document metadata and the external-content
// FTS5 chunk index (ticket #177, ADR-0010). Chunk bodies live once in
// project_doc_chunks; project_doc_fts indexes them and is maintained by the
// insert/delete/update triggers in 026_init.sql.

// ProjectDocumentStatus values stored in project_documents.status.
const (
	ProjectDocIndexed    = "indexed"
	ProjectDocNoText     = "no_text_layer"
	ProjectDocSkipped    = "skipped"
	ProjectDocError      = "error"
	maxProjectDocResults = 10
)

// ProjectDocument is one indexed file of a project, addressed by its path
// relative to the project root.
type ProjectDocument struct {
	ID           string
	ProjectID    string
	RelPath      string
	Format       string
	Title        string
	SizeBytes    int64
	MtimeNS      int64
	SHA256       string
	Status       string
	ErrorMessage string
	PartCount    int
	IndexedAt    time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

// ProjectDocChunk is one retrievable part of a document. PartIndex is 1-based
// and aligns 1:1 with read_document(path, part).
type ProjectDocChunk struct {
	ID        int64
	DocID     string
	ProjectID string
	PartIndex int
	Anchor    string
	Heading   string
	Content   string
}

// ProjectDocHit is one ranked search hit with the FTS5 snippet.
type ProjectDocHit struct {
	RelPath   string
	Format    string
	Title     string
	PartIndex int
	Anchor    string
	IndexedAt time.Time
	Snippet   string
	Score     float64
}

func scanProjectDocument(row interface {
	Scan(...any) error
}) (ProjectDocument, error) {
	var d ProjectDocument
	var indexed, created, updated string
	err := row.Scan(
		&d.ID, &d.ProjectID, &d.RelPath, &d.Format, &d.Title,
		&d.SizeBytes, &d.MtimeNS, &d.SHA256, &d.Status, &d.ErrorMessage,
		&d.PartCount, &indexed, &created, &updated,
	)
	if err != nil {
		return ProjectDocument{}, err
	}
	d.IndexedAt, d.CreatedAt, d.UpdatedAt =
		parseStamp(indexed), parseStamp(created), parseStamp(updated)
	return d, nil
}

const projectDocumentColumns = `id, project_id, rel_path, format, title,
	size_bytes, mtime_ns, sha256, status, error_message, part_count,
	indexed_at, created_at, updated_at`

func projectDocumentArgs(d ProjectDocument) []any {
	return []any{
		d.ID, d.ProjectID, d.RelPath, d.Format, d.Title,
		d.SizeBytes, d.MtimeNS, d.SHA256, d.Status, d.ErrorMessage,
		d.PartCount, stamp(d.IndexedAt), stamp(d.CreatedAt), stamp(d.UpdatedAt),
	}
}

// UpsertProjectDocument records or refreshes one document's metadata. Chunks
// are replaced separately via ReplaceProjectDocChunks.
func (s *Store) UpsertProjectDocument(ctx context.Context, d ProjectDocument) error {
	return withBusyRetry(ctx, 20, func() error {
		_, err := s.db.ExecContext(ctx,
			`INSERT INTO project_documents(`+projectDocumentColumns+`)
			 VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)
			 ON CONFLICT(id) DO UPDATE SET
				project_id = excluded.project_id, rel_path = excluded.rel_path,
				format = excluded.format, title = excluded.title,
				size_bytes = excluded.size_bytes, mtime_ns = excluded.mtime_ns,
				sha256 = excluded.sha256, status = excluded.status,
				error_message = excluded.error_message, part_count = excluded.part_count,
				indexed_at = excluded.indexed_at, updated_at = excluded.updated_at`,
			projectDocumentArgs(d)...)
		return err
	})
}

// GetProjectDocument loads one document by ID.
func (s *Store) GetProjectDocument(ctx context.Context, id string) (ProjectDocument, error) {
	d, err := scanProjectDocument(s.db.QueryRowContext(ctx,
		`SELECT `+projectDocumentColumns+` FROM project_documents WHERE id = ?`, id))
	if err == sql.ErrNoRows {
		return ProjectDocument{}, domain.ErrNotFound
	}
	return d, err
}

// ListProjectDocuments returns every document of a project ordered by path.
func (s *Store) ListProjectDocuments(ctx context.Context, projectID string) ([]ProjectDocument, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+projectDocumentColumns+` FROM project_documents
		 WHERE project_id = ? ORDER BY rel_path`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectDocument
	for rows.Next() {
		d, err := scanProjectDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// DeleteProjectDocument removes one document and its chunks. Chunks are
// deleted explicitly first so the FTS delete trigger fires even where
// foreign-key cascades would skip triggers.
func (s *Store) DeleteProjectDocument(ctx context.Context, id string) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.deleteProjectDocumentOnce(ctx, id)
	})
}

func (s *Store) deleteProjectDocumentOnce(ctx context.Context, id string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM project_doc_chunks WHERE doc_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx,
		`DELETE FROM project_documents WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return domain.ErrNotFound
	}
	return tx.Commit()
}

// ReplaceProjectDocChunks swaps a document's chunks atomically and records the
// new part count. The FTS triggers reindex the new rows on commit.
func (s *Store) ReplaceProjectDocChunks(ctx context.Context, docID, projectID string, chunks []ProjectDocChunk, indexedAt time.Time) error {
	return withBusyRetry(ctx, 20, func() error {
		return s.replaceProjectDocChunksOnce(ctx, docID, projectID, chunks, indexedAt)
	})
}

func (s *Store) replaceProjectDocChunksOnce(ctx context.Context, docID, projectID string, chunks []ProjectDocChunk, indexedAt time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx,
		`DELETE FROM project_doc_chunks WHERE doc_id = ?`, docID); err != nil {
		return err
	}
	for _, c := range chunks {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO project_doc_chunks(doc_id, project_id, part_index, anchor, heading, content)
			 VALUES(?,?,?,?,?,?)`,
			docID, projectID, c.PartIndex, c.Anchor, c.Heading, c.Content); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE project_documents SET part_count = ?, indexed_at = ?, updated_at = ?
		 WHERE id = ?`, len(chunks), stamp(indexedAt), stamp(indexedAt), docID); err != nil {
		return err
	}
	return tx.Commit()
}

// SearchProjectDocs ranks indexed chunks of one project by BM25 with the
// heading weighted above the body. Isolation is by project_id: an empty
// project never matches. pathPrefix optionally narrows to one folder.
func (s *Store) SearchProjectDocs(ctx context.Context, projectID, raw, pathPrefix string, limit int) ([]ProjectDocHit, error) {
	if projectID == "" {
		return nil, nil
	}
	match := ftsQuery(raw)
	if match == "" {
		return nil, nil
	}
	if limit <= 0 || limit > maxProjectDocResults {
		limit = 5
	}
	like := "%"
	likeArg := ""
	if trimmed := strings.Trim(strings.TrimSpace(pathPrefix), "/"); trimmed != "" {
		if strings.Contains(trimmed, "..") {
			return nil, domain.ErrInvalidArgument
		}
		like = escapeLike(trimmed) + "/%"
		likeArg = trimmed + "/"
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT d.rel_path, d.format, d.title, c.part_index, c.anchor, d.indexed_at,
		       bm25(project_doc_fts, 2.5, 1.0) AS rank,
		       snippet(project_doc_fts, 1, '', '', '…', 20) AS snippet
		FROM project_doc_fts
		JOIN project_doc_chunks AS c ON c.id = project_doc_fts.rowid
		JOIN project_documents AS d ON d.id = c.doc_id
		WHERE project_doc_fts MATCH ?
		  AND c.project_id = ?
		  AND (? = '' OR d.rel_path LIKE ? ESCAPE '\')
		ORDER BY rank, c.id
		LIMIT ?`, match, projectID, likeArg, like, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectDocHit
	for rows.Next() {
		var hit ProjectDocHit
		var indexed string
		var rank float64
		if err := rows.Scan(&hit.RelPath, &hit.Format, &hit.Title,
			&hit.PartIndex, &hit.Anchor, &indexed, &rank, &hit.Snippet); err != nil {
			return nil, err
		}
		hit.IndexedAt = parseStamp(indexed)
		hit.Score = rank
		out = append(out, hit)
	}
	return out, rows.Err()
}

// escapeLike escapes FTS path-prefix wildcards for the LIKE filter.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	return strings.ReplaceAll(s, `_`, `\_`)
}
