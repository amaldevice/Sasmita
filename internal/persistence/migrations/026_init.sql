-- Ticket #177 P1: Project Knowledge document metadata and FTS5 chunk index.
-- (Spec text names 024, but 024/025 are taken by #175; this lands as 026.)
-- Project instructions ride on projects; chunk bodies live once in
-- project_doc_chunks while project_doc_fts is an external-content index over
-- them (contentless is unsuitable: snippet() cannot read it back).
ALTER TABLE projects ADD COLUMN instructions TEXT NOT NULL DEFAULT '';

CREATE TABLE project_documents (
    id            TEXT PRIMARY KEY,
    project_id    TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    rel_path      TEXT NOT NULL,
    format        TEXT NOT NULL,
    title         TEXT NOT NULL DEFAULT '',
    size_bytes    INTEGER NOT NULL DEFAULT 0,
    mtime_ns      INTEGER NOT NULL DEFAULT 0,
    sha256        TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'indexed',
    error_message TEXT NOT NULL DEFAULT '',
    part_count    INTEGER NOT NULL DEFAULT 0,
    indexed_at    TEXT NOT NULL,
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL,
    UNIQUE(project_id, rel_path)
);
CREATE INDEX idx_project_documents_project ON project_documents(project_id, rel_path);

CREATE TABLE project_doc_chunks (
    id         INTEGER PRIMARY KEY AUTOINCREMENT,
    doc_id     TEXT NOT NULL REFERENCES project_documents(id) ON DELETE CASCADE,
    project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    part_index INTEGER NOT NULL,
    anchor     TEXT NOT NULL,
    heading    TEXT NOT NULL DEFAULT '',
    content    TEXT NOT NULL
);
CREATE INDEX idx_project_doc_chunks_doc ON project_doc_chunks(doc_id, part_index);
CREATE INDEX idx_project_doc_chunks_project ON project_doc_chunks(project_id);

CREATE VIRTUAL TABLE project_doc_fts USING fts5(
    heading,
    content,
    content='project_doc_chunks',
    content_rowid='id',
    tokenize='unicode61 remove_diacritics 2',
    prefix='2 3'
);

CREATE TRIGGER project_doc_chunks_ai AFTER INSERT ON project_doc_chunks BEGIN
    INSERT INTO project_doc_fts(rowid, heading, content)
    VALUES (new.id, new.heading, new.content);
END;
CREATE TRIGGER project_doc_chunks_ad AFTER DELETE ON project_doc_chunks BEGIN
    INSERT INTO project_doc_fts(project_doc_fts, rowid, heading, content)
    VALUES ('delete', old.id, old.heading, old.content);
END;
CREATE TRIGGER project_doc_chunks_au AFTER UPDATE OF heading, content ON project_doc_chunks BEGIN
    INSERT INTO project_doc_fts(project_doc_fts, rowid, heading, content)
    VALUES ('delete', old.id, old.heading, old.content);
    INSERT INTO project_doc_fts(rowid, heading, content)
    VALUES (new.id, new.heading, new.content);
END;
