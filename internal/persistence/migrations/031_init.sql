-- Ticket #276 (spec #266 bug 9): each section carries its own monotonic
-- revision counter for optimistic concurrency on user edits and approvals.
-- It is separate from `version`, which is the artifact version number.
ALTER TABLE generation_sections ADD COLUMN revision INTEGER NOT NULL DEFAULT 0;
