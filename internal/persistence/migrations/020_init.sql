-- Ticket #71: recorded audio duration. The column stays nullable so rows
-- imported before this migration keep working; video (#72) reuses it without
-- adding another migration. No bytes are stored in SQLite.
ALTER TABLE media_items ADD COLUMN duration_seconds REAL;
