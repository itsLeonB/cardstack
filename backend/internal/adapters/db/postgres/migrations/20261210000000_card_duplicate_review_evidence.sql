-- +goose Up
ALTER TABLE card_source_records
    ADD COLUMN name TEXT NOT NULL DEFAULT '',
    ADD COLUMN candidates JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN local_image_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN local_image_evidence JSONB NOT NULL DEFAULT '[]';

-- +goose Down
ALTER TABLE card_source_records
    DROP COLUMN local_image_evidence,
    DROP COLUMN local_image_version,
    DROP COLUMN candidates,
    DROP COLUMN name;
