-- +goose Up
ALTER TABLE binder_leaves
    ADD COLUMN front_page_id UUID NOT NULL DEFAULT gen_random_uuid(),
    ADD COLUMN back_page_id UUID NOT NULL DEFAULT gen_random_uuid();

-- +goose Down
ALTER TABLE binder_leaves
    DROP COLUMN front_page_id,
    DROP COLUMN back_page_id;
