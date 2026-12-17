-- +goose Up
ALTER TABLE catalog_attempts ADD COLUMN heartbeat_at timestamptz;

-- +goose Down
ALTER TABLE catalog_attempts DROP COLUMN heartbeat_at;
