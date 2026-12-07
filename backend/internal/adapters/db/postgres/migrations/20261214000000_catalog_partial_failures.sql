-- +goose Up
ALTER TABLE catalog_runs
    ADD COLUMN ingestion_missing_images integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_hosting_only integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_retryable_errors integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE catalog_runs
    DROP COLUMN ingestion_missing_images,
    DROP COLUMN ingestion_hosting_only,
    DROP COLUMN ingestion_retryable_errors;
