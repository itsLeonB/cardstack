-- +goose Up
ALTER TABLE catalog_runs
    ADD COLUMN ingestion_cards_without_hosted_image integer,
    ADD COLUMN ingestion_missing_source_images integer NOT NULL DEFAULT 0,
    ADD COLUMN ingestion_invalid_source_images integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE catalog_runs
    DROP COLUMN ingestion_cards_without_hosted_image,
    DROP COLUMN ingestion_missing_source_images,
    DROP COLUMN ingestion_invalid_source_images;
