-- +goose Up
CREATE TABLE catalog_runs (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    state TEXT NOT NULL DEFAULT 'pending' CHECK (state IN ('pending', 'active', 'failed', 'success')),
    step TEXT NOT NULL DEFAULT 'ingest-asia',
    safe_error TEXT NOT NULL DEFAULT '',
    dispatch_id UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000'
);
CREATE UNIQUE INDEX catalog_runs_one_active ON catalog_runs ((true)) WHERE state IN ('pending', 'active');
CREATE INDEX catalog_runs_latest ON catalog_runs (created_at DESC);

ALTER TABLE cards
    ADD COLUMN upstream_image_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN upstream_image_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN image_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN image_upload_pending BOOLEAN NOT NULL DEFAULT false,
    ADD COLUMN image_upload_expires_at TIMESTAMPTZ,
    ADD COLUMN pending_image_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN image_edit_revision BIGINT NOT NULL DEFAULT 0;
ALTER TABLE card_embeddings ADD COLUMN image_version TEXT NOT NULL DEFAULT '';
ALTER TABLE embedding_batch_cards ADD COLUMN image_version TEXT NOT NULL DEFAULT '';
CREATE INDEX embedding_batch_cards_card_id_idx ON embedding_batch_cards (card_id);

ALTER TABLE embedding_batches
    DROP CONSTRAINT embedding_batches_state_check,
    DROP CONSTRAINT embedding_batches_job_name_key,
    ADD COLUMN correlation TEXT NOT NULL DEFAULT '',
    ADD COLUMN input_name TEXT NOT NULL DEFAULT '',
    ADD COLUMN manifest JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN image_versions JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN collection_attempts INTEGER NOT NULL DEFAULT 0 CHECK (collection_attempts BETWEEN 0 AND 5),
    ADD COLUMN next_check_at TIMESTAMPTZ,
    ADD COLUMN collection_error TEXT NOT NULL DEFAULT '',
    ADD COLUMN outcomes JSONB NOT NULL DEFAULT '{}',
    ADD CONSTRAINT embedding_batches_state_check CHECK (state IN ('submitted', 'collected', 'failed', 'uncertain'));
CREATE UNIQUE INDEX embedding_batches_job_name_key ON embedding_batches (job_name) WHERE job_name <> '';
CREATE UNIQUE INDEX embedding_batches_correlation_key ON embedding_batches (correlation) WHERE correlation <> '';

-- +goose Down
DROP INDEX embedding_batches_correlation_key;
DROP INDEX embedding_batches_job_name_key;
ALTER TABLE embedding_batches
    DROP CONSTRAINT embedding_batches_state_check,
    DROP COLUMN correlation,
    DROP COLUMN input_name,
    DROP COLUMN manifest,
    DROP COLUMN image_versions,
    DROP COLUMN collection_attempts,
    DROP COLUMN next_check_at,
    DROP COLUMN collection_error,
    DROP COLUMN outcomes,
    ADD CONSTRAINT embedding_batches_state_check CHECK (state IN ('submitted', 'collected', 'failed')),
    ADD CONSTRAINT embedding_batches_job_name_key UNIQUE (job_name);
DROP INDEX embedding_batch_cards_card_id_idx;
ALTER TABLE embedding_batch_cards DROP COLUMN image_version;
ALTER TABLE card_embeddings DROP COLUMN image_version;
ALTER TABLE cards
    DROP COLUMN upstream_image_version,
    DROP COLUMN upstream_image_url,
    DROP COLUMN image_version,
    DROP COLUMN image_upload_pending,
    DROP COLUMN image_upload_expires_at,
    DROP COLUMN pending_image_version,
    DROP COLUMN image_edit_revision;
DROP TABLE catalog_runs;
