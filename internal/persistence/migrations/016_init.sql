-- Ticket #66: metadata for imported media. The bytes live in an app-owned
-- content-addressed store beside the artifacts directory; raw bytes never enter
-- SQLite and never cross IPC. Canonical history references media_items.id.
CREATE TABLE media_items (
    id              TEXT PRIMARY KEY,
    hash            TEXT NOT NULL UNIQUE,
    kind            TEXT NOT NULL,
    mime_type       TEXT NOT NULL,
    size_bytes      INTEGER NOT NULL,
    width           INTEGER NOT NULL,
    height          INTEGER NOT NULL,
    original_name   TEXT NOT NULL,
    conversation_id TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    created_at      TEXT NOT NULL
);

CREATE INDEX media_items_conversation_idx ON media_items(conversation_id);
