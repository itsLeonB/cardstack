-- +goose Up
ALTER TABLE card_source_records
    ADD COLUMN decision_history JSONB NOT NULL DEFAULT '[]',
    ADD COLUMN resolved_version TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE card_source_records
    DROP COLUMN resolved_version,
    DROP COLUMN decision_history;
