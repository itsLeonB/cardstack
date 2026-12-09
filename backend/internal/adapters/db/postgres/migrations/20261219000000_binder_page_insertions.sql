-- +goose Up
CREATE TABLE binder_page_insertions (
    id UUID PRIMARY KEY DEFAULT uuidv7(),
    collection_id UUID NOT NULL REFERENCES collections (id) ON DELETE CASCADE,
    operation_id UUID NOT NULL CHECK (operation_id <> '00000000-0000-0000-0000-000000000000'::uuid),
    page INTEGER NOT NULL CHECK (page BETWEEN 1 AND 200),
    placement TEXT NOT NULL CHECK (placement IN ('before', 'after')),
    reserve_last_page BOOLEAN NOT NULL,
    expected_leaf_count INTEGER NOT NULL CHECK (expected_leaf_count BETWEEN 1 AND 100),
    result_rows INTEGER NOT NULL CHECK (result_rows BETWEEN 1 AND 6),
    result_columns INTEGER NOT NULL CHECK (result_columns BETWEEN 1 AND 6),
    result_leaf_count INTEGER NOT NULL CHECK (result_leaf_count BETWEEN 1 AND 100),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    UNIQUE (collection_id, operation_id)
);

-- +goose Down
DROP TABLE binder_page_insertions;
