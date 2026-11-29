-- MCP servers are opt-in: a newly added server stays disabled until the user
-- enables it. Only env/header NAMES and an opaque Keychain reference live
-- here; values and tokens never enter SQLite (TAD §15.6).
CREATE TABLE mcp_servers (
    id TEXT PRIMARY KEY,
    name TEXT NOT NULL,
    transport TEXT NOT NULL DEFAULT 'stdio',
    command TEXT NOT NULL DEFAULT '',
    args_json TEXT NOT NULL DEFAULT '[]',
    env_names_json TEXT NOT NULL DEFAULT '[]',
    header_names_json TEXT NOT NULL DEFAULT '[]',
    secret_ref TEXT NOT NULL DEFAULT '',
    enabled INTEGER NOT NULL DEFAULT 0,
    startup_timeout_ms INTEGER NOT NULL DEFAULT 10000,
    call_timeout_ms INTEGER NOT NULL DEFAULT 30000,
    idle_timeout_ms INTEGER NOT NULL DEFAULT 60000,
    concurrency INTEGER NOT NULL DEFAULT 2,
    permission_profile TEXT NOT NULL DEFAULT 'read_only',
    created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

-- Descriptions are untrusted data from the server. They are cached verbatim
-- for the Settings view and never interpreted as instructions (TAD §20).
CREATE TABLE mcp_tool_cache (
    server_id TEXT NOT NULL REFERENCES mcp_servers(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    schema_hash TEXT NOT NULL DEFAULT '',
    input_schema_json TEXT NOT NULL DEFAULT '{}',
    discovered_at TEXT NOT NULL,
    PRIMARY KEY (server_id, name)
);

CREATE INDEX mcp_tool_cache_server_idx ON mcp_tool_cache(server_id);
