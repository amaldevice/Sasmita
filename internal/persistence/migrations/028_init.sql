-- Ticket #195/#196: ACP provider profiles name an Omniflow-ACP adapter or a
-- custom executable command plus an optional model, with no base URL.
ALTER TABLE provider_profiles ADD COLUMN acp_adapter TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_profiles ADD COLUMN acp_command TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_profiles ADD COLUMN acp_model TEXT NOT NULL DEFAULT '';
