-- +goose Up
CREATE TABLE card_source_records (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    source TEXT NOT NULL CHECK (source IN ('pokemon-asia', 'tcgcollector')),
    upstream_id TEXT NOT NULL CHECK (upstream_id <> ''),
    expansion_set_id UUID NOT NULL REFERENCES expansion_sets(id) ON DELETE RESTRICT,
    number TEXT NOT NULL CHECK (number <> ''),
    reference_url TEXT NOT NULL DEFAULT '',
    card_id UUID REFERENCES cards(id) ON DELETE RESTRICT,
    accepted_number TEXT NOT NULL DEFAULT '',
    accepted_expansion_set_id UUID REFERENCES expansion_sets(id) ON DELETE RESTRICT,
    reason TEXT NOT NULL DEFAULT '',
    UNIQUE (source, upstream_id),
    UNIQUE (source, card_id),
    CHECK ((card_id IS NULL AND accepted_number = '' AND accepted_expansion_set_id IS NULL) OR
           (card_id IS NOT NULL AND accepted_number <> '' AND accepted_expansion_set_id IS NOT NULL))
);
CREATE INDEX card_source_records_set_idx ON card_source_records (expansion_set_id);
CREATE INDEX card_source_records_card_idx ON card_source_records (card_id);
CREATE INDEX card_source_records_accepted_set_idx ON card_source_records (accepted_expansion_set_id);

-- +goose Down
DROP TABLE card_source_records;
