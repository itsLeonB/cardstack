-- +goose Up
ALTER TABLE card_source_records DROP CONSTRAINT card_source_records_number_check;
ALTER TABLE card_source_records ADD CONSTRAINT card_source_records_number_check
    CHECK (number <> '' OR (reason = 'metadata-unavailable' AND card_id IS NULL AND accepted_expansion_set_id IS NULL AND accepted_number = ''));

-- +goose Down
ALTER TABLE card_source_records DROP CONSTRAINT card_source_records_number_check;
ALTER TABLE card_source_records ADD CONSTRAINT card_source_records_number_check CHECK (number <> '');
