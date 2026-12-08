-- Ticket #175 T1: standalone Reports. generation_tasks.conversation_id becomes
-- optional (NULL = standalone, no hidden/system conversation) with an optional
-- project_id link; runs.conversation_id becomes nullable so a standalone
-- Report's run persists without a chat. Deleting a chat still cascades only
-- its linked Reports; standalone rows (NULL) survive.
-- SQLite cannot drop NOT NULL in place, so each column goes through
-- add/copy/drop/rename. Both columns are child-side (they reference
-- conversations), and the per-column indexes are dropped first because
-- DROP COLUMN refuses an indexed column.

DROP INDEX IF EXISTS idx_generation_tasks_conversation;
ALTER TABLE generation_tasks ADD COLUMN conversation_id_new TEXT REFERENCES conversations(id) ON DELETE CASCADE;
UPDATE generation_tasks SET conversation_id_new = conversation_id;
ALTER TABLE generation_tasks DROP COLUMN conversation_id;
ALTER TABLE generation_tasks RENAME COLUMN conversation_id_new TO conversation_id;
CREATE INDEX IF NOT EXISTS idx_generation_tasks_conversation
    ON generation_tasks(conversation_id);

-- Optional Project link for a standalone Report (empty = no project).
ALTER TABLE generation_tasks ADD COLUMN project_id TEXT NOT NULL DEFAULT '';

DROP INDEX IF EXISTS idx_runs_conversation;
ALTER TABLE runs ADD COLUMN conversation_id_new TEXT REFERENCES conversations(id) ON DELETE CASCADE;
UPDATE runs SET conversation_id_new = conversation_id;
ALTER TABLE runs DROP COLUMN conversation_id;
ALTER TABLE runs RENAME COLUMN conversation_id_new TO conversation_id;
CREATE INDEX IF NOT EXISTS idx_runs_conversation
    ON runs(conversation_id);

-- The all-Reports list orders by recency.
CREATE INDEX IF NOT EXISTS idx_generation_tasks_updated
    ON generation_tasks(updated_at DESC);
