-- +goose Up
CREATE TABLE card_id_aliases (
    retired_id uuid PRIMARY KEY CHECK (retired_id <> '00000000-0000-0000-0000-000000000000'),
    card_id uuid NOT NULL REFERENCES cards(id) ON DELETE RESTRICT ON UPDATE RESTRICT,
    CHECK (retired_id <> card_id)
);
CREATE INDEX card_id_aliases_card_id_idx ON card_id_aliases(card_id);

-- Direct, permanent aliases only: a target must stay a live Card, not another alias.
-- Serialize the cross-table check with Card creation, including concurrent inserts.
-- +goose StatementBegin
CREATE FUNCTION guard_card_identity() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
    IF TG_TABLE_NAME = 'card_id_aliases' THEN
        IF TG_OP <> 'INSERT' THEN
            RAISE EXCEPTION 'Card aliases are permanent' USING ERRCODE = '23514';
        END IF;
        PERFORM pg_advisory_xact_lock(hashtextextended(NEW.retired_id::text, 736482901));
        IF EXISTS (SELECT 1 FROM cards WHERE id = NEW.retired_id)
           OR EXISTS (SELECT 1 FROM card_id_aliases WHERE retired_id = NEW.card_id OR card_id = NEW.retired_id) THEN
            RAISE EXCEPTION 'Card alias must map an unused ID directly to a live Card' USING ERRCODE = '23514';
        END IF;
    ELSE
        PERFORM pg_advisory_xact_lock(hashtextextended(NEW.id::text, 736482901));
        IF EXISTS (SELECT 1 FROM card_id_aliases WHERE retired_id = NEW.id) THEN
            RAISE EXCEPTION 'Retired Card IDs cannot be reused' USING ERRCODE = '23514';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd
CREATE TRIGGER card_id_alias_guard BEFORE INSERT OR UPDATE OR DELETE ON card_id_aliases
    FOR EACH ROW EXECUTE FUNCTION guard_card_identity();
CREATE TRIGGER card_identity_guard BEFORE INSERT OR UPDATE OF id ON cards
    FOR EACH ROW EXECUTE FUNCTION guard_card_identity();

-- +goose Down
DROP TRIGGER card_identity_guard ON cards;
DROP TRIGGER card_id_alias_guard ON card_id_aliases;
DROP FUNCTION guard_card_identity();
DROP TABLE card_id_aliases;
