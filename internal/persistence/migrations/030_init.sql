-- Ticket #232: ACP runs carry their provider kind durably so an interrupted
-- ACP run is identifiable after restart (no native checkpoint replay), and
-- ACP approvals bind to the provider session that asked.
ALTER TABLE runs ADD COLUMN provider_kind TEXT NOT NULL DEFAULT '';
ALTER TABLE approvals ADD COLUMN provider_session_id TEXT NOT NULL DEFAULT '';
ALTER TABLE approvals ADD COLUMN attempt_id TEXT NOT NULL DEFAULT '';
-- An ACP decision from one provider session must not occupy the binding slot
-- of another session: the unique binding gains the session dimension
-- (native approvals keep '' and their previous uniqueness).
DROP INDEX IF EXISTS idx_approvals_binding;
CREATE UNIQUE INDEX idx_approvals_binding ON approvals(run_id, call_id, args_hash, policy_hash, provider_session_id);
