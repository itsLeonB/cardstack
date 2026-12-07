-- +goose Up
ALTER TABLE card_source_records
    ADD COLUMN observed_card JSONB NOT NULL DEFAULT '{}',
    ADD COLUMN decision TEXT NOT NULL DEFAULT '' CHECK (decision IN ('', 'same', 'different', 'pending')),
    ADD COLUMN decision_card_id UUID REFERENCES cards(id) ON DELETE SET NULL,
    ADD COLUMN reviewed_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN reused_number BOOLEAN NOT NULL DEFAULT false;
CREATE INDEX card_source_records_decision_card_idx ON card_source_records (decision_card_id);
DROP INDEX idx_cards_expansion_set_id_local_id;
CREATE INDEX idx_cards_expansion_set_id_local_id ON cards (expansion_set_id, local_id);

-- +goose Down
-- Refuse rollback while reviewed distinct Cards share a number; never delete them.
DROP INDEX idx_cards_expansion_set_id_local_id;
CREATE UNIQUE INDEX idx_cards_expansion_set_id_local_id ON cards (expansion_set_id, local_id);
ALTER TABLE card_source_records
    DROP COLUMN reused_number,
    DROP COLUMN reviewed_version,
    DROP COLUMN decision_card_id,
    DROP COLUMN decision,
    DROP COLUMN observed_card;
