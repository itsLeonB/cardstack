-- +goose Up
ALTER TABLE card_source_records
    ADD COLUMN image_url TEXT NOT NULL DEFAULT '',
    ADD COLUMN image_state TEXT NOT NULL DEFAULT 'unknown' CHECK (image_state IN ('unknown', 'missing', 'invalid', 'fetch-failed', 'validated', 'hosted')),
    ADD COLUMN validated_image_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN hosted_image_version TEXT NOT NULL DEFAULT '',
    ADD COLUMN hosted_image_key TEXT NOT NULL DEFAULT '',
    ADD CONSTRAINT card_source_hosted_proof CHECK ((hosted_image_version = '' AND hosted_image_key = '') OR (hosted_image_version <> '' AND hosted_image_key <> ''));

-- +goose Down
ALTER TABLE card_source_records
    DROP CONSTRAINT card_source_hosted_proof,
    DROP COLUMN hosted_image_key,
    DROP COLUMN hosted_image_version,
    DROP COLUMN validated_image_version,
    DROP COLUMN image_state,
    DROP COLUMN image_url;
