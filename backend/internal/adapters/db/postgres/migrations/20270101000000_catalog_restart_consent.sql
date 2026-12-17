-- +goose Up
ALTER TABLE catalog_runs ADD COLUMN confirmed_unknown jsonb NOT NULL DEFAULT '[]';
ALTER TABLE catalog_runs ADD COLUMN legacy_outcomes jsonb;

-- +goose Down
ALTER TABLE catalog_runs DROP COLUMN legacy_outcomes;
ALTER TABLE catalog_runs DROP COLUMN confirmed_unknown;
