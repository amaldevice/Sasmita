-- Ticket #86: long-form generation tasks (TAD §12). A task owns an approved
-- outline, bounded sections and the artifact IDs of the sections it has saved.
-- Canonical chat history is untouched: a report is its own persisted workflow.
CREATE TABLE IF NOT EXISTS generation_tasks (
    id                 TEXT PRIMARY KEY,
    conversation_id    TEXT NOT NULL REFERENCES conversations(id) ON DELETE CASCADE,
    title              TEXT NOT NULL DEFAULT '',
    prompt             TEXT NOT NULL DEFAULT '',
    model_ref          TEXT NOT NULL DEFAULT '',
    provider_id        TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL,
    outline_json       TEXT NOT NULL DEFAULT '[]',
    outline_approved   INTEGER NOT NULL DEFAULT 0,
    budget_tokens      INTEGER NOT NULL DEFAULT 0,
    used_tokens        INTEGER NOT NULL DEFAULT 0,
    continuity_summary TEXT NOT NULL DEFAULT '',
    references_json    TEXT NOT NULL DEFAULT '[]',
    artifact_ids_json  TEXT NOT NULL DEFAULT '[]',
    current_run_id     TEXT NOT NULL DEFAULT '',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_generation_tasks_conversation
    ON generation_tasks(conversation_id);

CREATE INDEX IF NOT EXISTS idx_generation_tasks_run
    ON generation_tasks(current_run_id);

CREATE TABLE IF NOT EXISTS generation_sections (
    id           TEXT PRIMARY KEY,
    task_id      TEXT NOT NULL REFERENCES generation_tasks(id) ON DELETE CASCADE,
    outline_id   TEXT NOT NULL DEFAULT '',
    position     INTEGER NOT NULL,
    title        TEXT NOT NULL DEFAULT '',
    requirements TEXT NOT NULL DEFAULT '',
    state        TEXT NOT NULL,
    content      TEXT NOT NULL DEFAULT '',
    artifact_id  TEXT NOT NULL DEFAULT '',
    version      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    UNIQUE(task_id, position)
);

CREATE INDEX IF NOT EXISTS idx_generation_sections_task
    ON generation_sections(task_id, position);
