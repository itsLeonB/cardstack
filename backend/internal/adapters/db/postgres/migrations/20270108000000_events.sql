-- +goose Up
CREATE TABLE events (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    profile_id UUID NOT NULL REFERENCES user_profiles(id) ON DELETE CASCADE,
    creation_key UUID NOT NULL,
    UNIQUE (profile_id, creation_key),
    name TEXT NOT NULL CHECK (btrim(name) <> ''),
    date DATE NOT NULL,
    deck_id UUID NOT NULL,
    deck_name_override TEXT NOT NULL,
    deck_display_name TEXT NOT NULL,
    deck_key_pokemon JSONB NOT NULL CHECK (jsonb_typeof(deck_key_pokemon) = 'array' AND jsonb_array_length(deck_key_pokemon) > 0)
);
CREATE INDEX events_profile_page_idx ON events(profile_id, date DESC, created_at DESC, id DESC);

-- Storing the BO1 game in the Round row enforces exactly one game per Round.
CREATE TABLE event_rounds (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    event_id UUID NOT NULL REFERENCES events(id) ON DELETE CASCADE,
    creation_key UUID NOT NULL,
    UNIQUE (event_id, creation_key),
    number INTEGER NOT NULL CHECK (number > 0),
    UNIQUE (event_id, number),
    opponent_name_override TEXT NOT NULL,
    opponent_key_pokemon JSONB NOT NULL CHECK (jsonb_typeof(opponent_key_pokemon) = 'array'),
    game_id UUID NOT NULL UNIQUE DEFAULT uuidv7(),
    version INTEGER NOT NULL CHECK (version > 0),
    first_player TEXT NOT NULL CHECK (first_player IN ('owner', 'opponent', 'unknown')),
    notes TEXT NOT NULL,
    result TEXT NOT NULL CHECK (result IN ('', 'win', 'loss', 'double_loss'))
);

-- +goose Down
DROP TABLE event_rounds;
DROP TABLE events;
