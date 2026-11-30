-- Web search usage is recorded without query text or page content (spec #115).
CREATE TABLE websearch_usage (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    run_id TEXT NOT NULL,
    provider_id TEXT NOT NULL DEFAULT '',
    egress TEXT NOT NULL DEFAULT '',
    result_count INTEGER NOT NULL DEFAULT 0,
    outcome TEXT NOT NULL,
    created_at TEXT NOT NULL
);
