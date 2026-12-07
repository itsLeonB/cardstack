-- +goose Up
-- IDs are repair evidence, not aliases or foreign keys to rows that a merge deletes.
CREATE TABLE card_merge_repairs (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    card_a_id UUID NOT NULL,
    card_b_id UUID NOT NULL,
    requested_survivor_id UUID,
    survivor_id UUID,
    retired_id UUID,
    fingerprint TEXT NOT NULL,
    before JSONB NOT NULL,
    after JSONB,
    completed_at TIMESTAMPTZ,
    CHECK (card_a_id <> card_b_id),
    CHECK ((completed_at IS NULL AND after IS NULL AND retired_id IS NULL) OR
           (completed_at IS NOT NULL AND after IS NOT NULL AND retired_id IS NOT NULL AND survivor_id IS NOT NULL))
);

-- +goose Down
DROP TABLE card_merge_repairs;
