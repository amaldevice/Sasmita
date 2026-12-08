-- Ticket #175 T2 (R-14): persist the report's ModeID. StartGeneration ignored
-- ModeID and every drafting run hardcoded penulisan; the task now carries the
-- requested mode (defaulted only when empty) so runs inherit it.
ALTER TABLE generation_tasks ADD COLUMN mode_id TEXT NOT NULL DEFAULT '';
