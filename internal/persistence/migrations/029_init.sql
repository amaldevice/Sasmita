-- Ticket #231: the Turn limit is Mode configuration. Custom Modes inherit
-- the default (8) and may override it; existing rows take the DEFAULT.
ALTER TABLE user_modes ADD COLUMN max_turns INTEGER NOT NULL DEFAULT 8;
