-- +goose Up
CREATE TABLE binder_page_confirmations (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    collection_id UUID NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    operation_id UUID NOT NULL CHECK (operation_id <> '00000000-0000-0000-0000-000000000000'::uuid),
    page INTEGER NOT NULL CHECK (page > 0),
    saved BOOLEAN NOT NULL,
    request_hash TEXT NOT NULL DEFAULT '',
    result JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (collection_id, operation_id),
    CHECK ((saved AND request_hash <> '' AND result IS NOT NULL) OR (NOT saved AND request_hash = '' AND result IS NULL))
);

-- +goose Down
DROP TABLE binder_page_confirmations;
