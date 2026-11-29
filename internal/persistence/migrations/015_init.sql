-- Provider profiles can pick the header that carries their key (Bearer,
-- x-api-key, or Azure's api-key) and send extra non-secret headers. Keys stay
-- in the Keychain; headers_json never holds a credential.
ALTER TABLE provider_profiles ADD COLUMN auth TEXT NOT NULL DEFAULT '';
ALTER TABLE provider_profiles ADD COLUMN headers_json TEXT NOT NULL DEFAULT '{}';
