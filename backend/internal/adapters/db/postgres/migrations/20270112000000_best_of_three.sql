-- +goose Up
-- Keep the original game inline. Its creation key follows a later game promoted to first.
ALTER TABLE event_rounds
    ADD COLUMN game_creation_key UUID NOT NULL DEFAULT '00000000-0000-0000-0000-000000000000',
    ADD COLUMN extra_games JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(extra_games) = 'array' AND jsonb_array_length(extra_games) <= 2),
    ADD COLUMN round_result TEXT NOT NULL DEFAULT '' CHECK (round_result IN ('', 'win', 'loss', 'double_loss'));
UPDATE event_rounds SET round_result = result;

-- +goose Down
-- Refuse to discard saved games on rollback.
ALTER TABLE event_rounds ADD CONSTRAINT bo1_only CHECK (extra_games = '[]');
ALTER TABLE event_rounds DROP COLUMN extra_games, DROP COLUMN game_creation_key, DROP COLUMN round_result;
