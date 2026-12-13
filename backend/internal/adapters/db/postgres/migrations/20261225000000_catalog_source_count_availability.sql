-- +goose Up
ALTER TABLE catalog_runs ADD COLUMN ingestion_source_counts_available boolean;

-- +goose Down
ALTER TABLE catalog_runs DROP COLUMN ingestion_source_counts_available;
