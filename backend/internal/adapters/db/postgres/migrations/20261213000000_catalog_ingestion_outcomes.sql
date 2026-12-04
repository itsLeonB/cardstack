-- +goose Up
ALTER TABLE catalog_runs
    ADD COLUMN ingestion_image_repairs integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_metadata_takeovers integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_new_cards integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_skipped integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_pending_review integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE catalog_runs
    DROP COLUMN ingestion_image_repairs,
    DROP COLUMN ingestion_metadata_takeovers,
    DROP COLUMN ingestion_new_cards,
    DROP COLUMN ingestion_skipped,
    DROP COLUMN ingestion_pending_review;
