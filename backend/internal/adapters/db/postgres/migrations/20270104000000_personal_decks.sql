-- +goose Up
CREATE TABLE decks (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    profile_id UUID NOT NULL REFERENCES user_profiles(id) ON DELETE CASCADE,
    name_override TEXT NOT NULL DEFAULT '',
    key_pokemon_names JSONB NOT NULL CHECK (jsonb_typeof(key_pokemon_names) = 'array' AND jsonb_array_length(key_pokemon_names) > 0)
);
CREATE INDEX decks_profile_id_idx ON decks(profile_id);

-- +goose Down
DROP TABLE decks;
