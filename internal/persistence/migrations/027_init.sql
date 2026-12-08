-- Ticket #179 S2: key-value application settings for skill source toggles
-- and the project-root trust gate. Stable keys (not an enum table) so new
-- toggles land without further migrations.
CREATE TABLE IF NOT EXISTS app_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL DEFAULT ''
);
