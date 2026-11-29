-- Ticket #83: user-defined Modes. The built-in catalog stays read-only in Go
-- (internal/modes/catalog.go); only Modes the user creates live here. Tool IDs
-- are references to built-in or MCP tools, never their schemas or descriptions.
CREATE TABLE IF NOT EXISTS user_modes (
    id                 TEXT PRIMARY KEY,
    name               TEXT NOT NULL,
    instructions       TEXT NOT NULL DEFAULT '',
    -- Sorted, deduplicated JSON array of explicit tool IDs (deterministic).
    tool_ids_json      TEXT NOT NULL DEFAULT '[]',
    skill_ids_json     TEXT NOT NULL DEFAULT '[]',
    workspace          TEXT NOT NULL DEFAULT 'none',
    permission_profile TEXT NOT NULL DEFAULT 'read-only',
    context_policy     TEXT NOT NULL DEFAULT 'full-history',
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL
);
