-- +goose Up
ALTER TABLE catalog_runs ADD COLUMN ingestion_version integer NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE catalog_runs DROP COLUMN ingestion_version;
