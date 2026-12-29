-- +goose Up
-- Earlier preview deployments applied the Match table before these columns existed.
ALTER TABLE played_matches
    ADD COLUMN IF NOT EXISTS version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    ADD COLUMN IF NOT EXISTS creation_key TEXT CHECK (length(creation_key) BETWEEN 1 AND 100);
UPDATE played_matches SET creation_key = 'legacy:' || id::text WHERE creation_key IS NULL;
ALTER TABLE played_matches ALTER COLUMN creation_key SET NOT NULL;
CREATE UNIQUE INDEX IF NOT EXISTS played_matches_profile_id_creation_key_key ON played_matches(profile_id, creation_key);

-- +goose Down
-- The initial schema also owns these columns; preserve saved retry identities on rollback.
SELECT 1;
