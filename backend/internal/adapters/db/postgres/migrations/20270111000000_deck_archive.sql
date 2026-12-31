-- +goose Up
ALTER TABLE decks ADD COLUMN archived BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX events_deck_id_idx ON events(deck_id);
CREATE INDEX played_matches_deck_id_idx ON played_matches(deck_id);

-- +goose Down
DROP INDEX played_matches_deck_id_idx;
DROP INDEX events_deck_id_idx;ALTER TABLE decks DROP COLUMN archived;
