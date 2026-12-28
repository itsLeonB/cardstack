-- +goose Up
CREATE TABLE played_matches (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    version INTEGER NOT NULL DEFAULT 1 CHECK (version >= 1),
    profile_id UUID NOT NULL REFERENCES user_profiles(id) ON DELETE CASCADE,
    creation_key TEXT NOT NULL CHECK (length(creation_key) BETWEEN 1 AND 100),
    UNIQUE (profile_id, creation_key),
    played_date DATE NOT NULL DEFAULT CURRENT_DATE,
    event_name TEXT NOT NULL DEFAULT '',
    first_player TEXT NOT NULL DEFAULT 'unknown' CHECK (first_player IN ('owner', 'opponent', 'unknown')),
    notes TEXT NOT NULL DEFAULT '',
    result TEXT NOT NULL DEFAULT '' CHECK (result IN ('', 'win', 'loss', 'double_loss')),
    -- The Deck identity is a historical snapshot, not a live relation.
    deck_id UUID NOT NULL,
    deck_name_override TEXT NOT NULL DEFAULT '',
    deck_display_name TEXT NOT NULL,
    deck_key_pokemon JSONB NOT NULL CHECK (jsonb_typeof(deck_key_pokemon) = 'array' AND jsonb_array_length(deck_key_pokemon) > 0),
    opponent_name_override TEXT NOT NULL DEFAULT '',
    opponent_key_pokemon JSONB NOT NULL DEFAULT '[]' CHECK (jsonb_typeof(opponent_key_pokemon) = 'array')
);
CREATE INDEX played_matches_profile_page_idx ON played_matches(profile_id, played_date DESC, id DESC);

-- +goose Down
DROP TABLE played_matches;
