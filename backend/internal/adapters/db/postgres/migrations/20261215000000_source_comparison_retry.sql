-- +goose Up
ALTER TABLE card_source_records ADD COLUMN comparison_failed boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE card_source_records DROP COLUMN comparison_failed;
