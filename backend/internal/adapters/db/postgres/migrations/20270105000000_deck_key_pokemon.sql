-- +goose Up
CREATE TABLE deck_key_pokemon (
    deck_id UUID NOT NULL REFERENCES decks(id) ON DELETE CASCADE,
    name TEXT COLLATE "C" NOT NULL CHECK (name <> ''),
    position INTEGER NOT NULL CHECK (position >= 0),
    PRIMARY KEY (deck_id, position),
    UNIQUE (deck_id, name)
);

INSERT INTO deck_key_pokemon (deck_id, name, position)
SELECT d.id, k.name, k.ordinality - 1
FROM decks d
CROSS JOIN LATERAL jsonb_array_elements_text(d.key_pokemon_names) WITH ORDINALITY AS k(name, ordinality);

ALTER TABLE decks DROP COLUMN key_pokemon_names;
CREATE INDEX decks_profile_page_idx ON decks(profile_id, created_at DESC, id DESC);
DROP INDEX decks_profile_id_idx;

-- +goose Down
CREATE INDEX decks_profile_id_idx ON decks(profile_id);
DROP INDEX decks_profile_page_idx;
ALTER TABLE decks ADD COLUMN key_pokemon_names JSONB;
UPDATE decks d SET key_pokemon_names = (
    SELECT jsonb_agg(k.name ORDER BY k.position)
    FROM deck_key_pokemon k WHERE k.deck_id = d.id
);
ALTER TABLE decks ALTER COLUMN key_pokemon_names SET NOT NULL,
    ADD CHECK (jsonb_typeof(key_pokemon_names) = 'array' AND jsonb_array_length(key_pokemon_names) > 0);
DROP TABLE deck_key_pokemon;
