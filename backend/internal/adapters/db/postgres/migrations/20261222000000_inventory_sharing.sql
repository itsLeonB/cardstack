-- +goose Up
ALTER TABLE user_profiles ADD COLUMN inventory_share_slug text;
CREATE UNIQUE INDEX user_profiles_inventory_share_slug_key ON user_profiles (inventory_share_slug);

-- +goose Down
ALTER TABLE user_profiles DROP COLUMN inventory_share_slug;
