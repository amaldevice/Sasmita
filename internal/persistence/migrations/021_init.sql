-- Web search provider chain. Only opaque references and names are stored;
-- API keys live in the OS credential store (ADR-0006, ADR-0009).
CREATE TABLE websearch_providers (
    id TEXT PRIMARY KEY,
    position INTEGER NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    secret_ref TEXT NOT NULL DEFAULT '',
    api_key_env TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
