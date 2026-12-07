-- Per-answer latency: TTFT and the provider generation span are persisted with
-- the usage record so they survive an application restart (ticket #140).
ALTER TABLE usage_records ADD COLUMN ttft_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE usage_records ADD COLUMN generation_ms INTEGER NOT NULL DEFAULT 0;
