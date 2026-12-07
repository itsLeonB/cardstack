-- +goose Up
-- Provider result keys keep the original request identity after a Card merge.
ALTER TABLE embedding_batch_cards ADD COLUMN request_card_id UUID;
UPDATE embedding_batch_cards SET request_card_id = card_id;
ALTER TABLE embedding_batch_cards ALTER COLUMN request_card_id SET NOT NULL;
ALTER TABLE embedding_batch_cards DROP CONSTRAINT embedding_batch_cards_pkey;
ALTER TABLE embedding_batch_cards ADD PRIMARY KEY (batch_id, request_card_id);

-- +goose Down
-- The old key cannot represent merged requests; fail rather than discard history.
ALTER TABLE embedding_batch_cards DROP CONSTRAINT embedding_batch_cards_pkey;
ALTER TABLE embedding_batch_cards ADD PRIMARY KEY (batch_id, card_id);
ALTER TABLE embedding_batch_cards DROP COLUMN request_card_id;
