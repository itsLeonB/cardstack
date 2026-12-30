-- +goose Up
ALTER TABLE events ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK (version > 0);

-- +goose Down
ALTER TABLE events DROP COLUMN version;
