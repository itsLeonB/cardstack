package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// These aliases are controlled fixtures, not evidence that a merge ran.
func persistCardAlias(t *testing.T, api testAPI, target uuid.UUID) uuid.UUID {
	t.Helper()
	retired := uuid.New()
	require.NoError(t, api.db.Exec("INSERT INTO card_id_aliases (retired_id, card_id) VALUES (?, ?)", retired, target).Error)
	return retired
}

func TestRetiredCardCatalog(t *testing.T) {
	api := newTestAPI(t)
	cards := newTestCards(t, 1)
	retired := persistCardAlias(t, api, cards[0])
	for _, query := range []string{retired.String(), cards[0].String(), retired.String() + "&cardId=" + cards[0].String()} {
		resp := api.Get("/catalog/cards?cardId=" + query)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var body cardsEnvelope
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
		require.Len(t, body.Data, 1)
		assert.Equal(t, cards[0], body.Data[0].ID)
	}
	hidden := persistCardAlias(t, api, newUnpublishedCard(t, api))
	resp := api.Get("/catalog/cards?cardId=" + hidden.String())
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var body cardsEnvelope
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	assert.Empty(t, body.Data)
}

func TestRetiredCardHoldings(t *testing.T) {
	api := newTestAPI(t)
	token := api.newUserToken(t)
	other := api.newUserToken(t)
	collection := newPlainCollection(t, api, token, 0)
	card := newTestCards(t, 1)[0]
	retired := persistCardAlias(t, api, card)
	addEntry(t, api, token, collection, retired, 3)
	assert.Equal(t, map[string]int{card.String(): 3}, entryQuantities(t, api, token, collection))
	resp := api.Get("/inventory/cards/"+retired.String()+"/holdings", bearer(token))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Contains(t, resp.Body.String(), collection)
	resp = api.Put("/collections/"+collection+"/entries/"+retired.String(), bearer(other), map[string]any{"quantity": 8})
	assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	resp = api.Put("/collections/"+collection+"/entries/"+retired.String(), bearer(token), map[string]any{"quantity": 5})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Equal(t, map[string]int{card.String(): 5}, entryQuantities(t, api, token, collection))
}

func TestRetiredCardWishlist(t *testing.T) {
	api := newTestAPI(t)
	token := api.newUserToken(t)
	other := api.newUserToken(t)
	card := newTestCards(t, 1)[0]
	retired := persistCardAlias(t, api, card)
	resp := api.Put("/wishlist/items/"+retired.String(), bearer(token), map[string]any{"quantity": 4})
	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	resp = api.Get("/wishlist?cardId="+retired.String(), bearer(token))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Contains(t, resp.Body.String(), card.String())
	assert.NotContains(t, resp.Body.String(), retired.String())
	assert.Equal(t, http.StatusNotFound, api.Delete("/wishlist/items/"+retired.String(), bearer(other)).Code)
	hidden := persistCardAlias(t, api, newUnpublishedCard(t, api))
	assert.Equal(t, http.StatusNotFound, api.Put("/wishlist/items/"+hidden.String(), bearer(token), map[string]any{"quantity": 1}).Code)
	assert.Equal(t, http.StatusNoContent, api.Delete("/wishlist/items/"+retired.String(), bearer(token)).Code)
}

func TestRetiredCardBinder(t *testing.T) {
	api := newTestAPI(t)
	token := api.newUserToken(t)
	other := api.newUserToken(t)
	collection := newBinderCollection(t, api, token)
	createBinder(t, api, token, collection, 2, 2, 1)
	card := newTestCards(t, 1)[0]
	retired := persistCardAlias(t, api, card)
	page := decodeBinderPage(t, placeCardAt(api, token, collection, 1, 1, 1, retired))
	assert.Equal(t, card.String(), page.Data.Slots[0].Card.ID)
	assert.Equal(t, 1, masterQuantity(t, api, token, card))
	assert.Equal(t, http.StatusNotFound, placeCardAt(api, other, collection, 1, 1, 2, retired).Code)
	hidden := persistCardAlias(t, api, newUnpublishedCard(t, api))
	assert.Equal(t, http.StatusNotFound, placeCardAt(api, token, collection, 1, 1, 2, hidden).Code)
	resp := postPlacements(api, token, collection, placementItem(retired, 1), placementItem(card, 2))
	assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
	assert.Equal(t, 1, masterQuantity(t, api, token, card))
}

func TestRetiredCardTrade(t *testing.T) {
	api := newTestAPI(t)
	token := api.newUserToken(t)
	other := api.newUserToken(t)
	collection := newPlainCollection(t, api, token, 0)
	foreign := newPlainCollection(t, api, other, 0)
	card := newTestCards(t, 1)[0]
	retired := persistCardAlias(t, api, card)
	addEntry(t, api, token, collection, card, 3)
	slug := createTrade(t, api, token)
	require.Equal(t, http.StatusOK, joinTrade(api, other, slug).Code)
	offer := func(token, collection string, card uuid.UUID) int {
		return api.Post("/trades/"+slug+"/items", bearer(token), map[string]any{"cardId": card, "sourceCollectionId": collection, "quantity": 2}).Code
	}
	assert.Equal(t, http.StatusNotFound, offer(api.newUserToken(t), foreign, retired))
	assert.Equal(t, http.StatusNotFound, offer(token, foreign, retired))
	require.Equal(t, http.StatusOK, offer(token, collection, retired))
	resp := getTrade(api, token, slug)
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Contains(t, resp.Body.String(), card.String())
	assert.NotContains(t, resp.Body.String(), retired.String())
	assert.Equal(t, http.StatusConflict, offer(token, collection, card))
	hidden := persistCardAlias(t, api, newUnpublishedCard(t, api))
	assert.Equal(t, http.StatusNotFound, offer(token, collection, hidden))
}

func TestRetiredCardFeedback(t *testing.T) {
	api := newTestAPI(t)
	token, _ := feedbackCaller(t, api)
	other, _ := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, token)
	card := seedFeedbackCard(t, api)
	retired := persistCardAlias(t, api, card)
	row := withCard(cardScanRow(collection, "confirmed"), retired, 1, "top")
	resp := api.Post(scanFeedbackPath, bearer(token), feedbackBatch(row))
	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	rows := rowsOf(t, api, collection)
	require.Len(t, rows, 1)
	require.NotNil(t, rows[0].CardID)
	assert.Equal(t, card, *rows[0].CardID)
	assert.Equal(t, http.StatusNotFound, api.Post(scanFeedbackPath, bearer(other), feedbackBatch(row)).Code)
	hidden := persistCardAlias(t, api, newUnpublishedCard(t, api))
	hiddenRow := withCard(cardScanRow(collection, "confirmed"), hidden, 1, "top")
	assert.Equal(t, http.StatusNotFound, api.Post(scanFeedbackPath, bearer(token), feedbackBatch(hiddenRow)).Code)
	require.Len(t, rowsOf(t, api, collection), 1)
}

func TestRetiredCardBatchConflicts(t *testing.T) {
	api := newTestAPI(t)
	token := api.newUserToken(t)
	collection := newPlainCollection(t, api, token, 0)
	destination := newPlainCollection(t, api, token, 0)
	card := newTestCards(t, 1)[0]
	retired := persistCardAlias(t, api, card)
	second := persistCardAlias(t, api, card)
	addEntry(t, api, token, collection, card, 3)
	for _, duplicate := range []uuid.UUID{card, second} {
		resp := api.Patch("/collections/"+collection+"/entries", bearer(token), map[string]any{"items": []map[string]any{{"cardId": retired, "quantity": 7}, {"cardId": duplicate, "quantity": 9}}})
		assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
		resp = moveEntries(api, token, collection, destination, retired, duplicate)
		assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
	}
	assert.Equal(t, map[string]int{card.String(): 3}, entryQuantities(t, api, token, collection))
	assert.Empty(t, entryQuantities(t, api, token, destination))
}

func TestCardAliasConstraints(t *testing.T) {
	api := newTestAPI(t)
	cards := newTestCards(t, 2)
	retired := persistCardAlias(t, api, cards[0])
	for _, tc := range []struct {
		name, sql string
		args      []any
		code      string
	}{
		{"self link", "INSERT INTO card_id_aliases VALUES (?, ?)", []any{cards[1], cards[1]}, "23514"},
		{"missing target", "INSERT INTO card_id_aliases VALUES (?, ?)", []any{uuid.New(), uuid.New()}, "23503"},
		{"live source", "INSERT INTO card_id_aliases VALUES (?, ?)", []any{cards[1], cards[0]}, "23514"},
		{"alias target", "INSERT INTO card_id_aliases VALUES (?, ?)", []any{uuid.New(), retired}, "23514"},
		{"cycle", "INSERT INTO card_id_aliases VALUES (?, ?)", []any{cards[0], retired}, "23514"},
		{"conflicting target", "INSERT INTO card_id_aliases VALUES (?, ?)", []any{retired, cards[1]}, "23505"},
		{"rewrite", "UPDATE card_id_aliases SET card_id = ? WHERE retired_id = ?", []any{cards[1], retired}, "23514"},
		{"forget retired ID", "DELETE FROM card_id_aliases WHERE retired_id = ?", []any{retired}, "23514"},
		{"delete target", "DELETE FROM cards WHERE id = ?", []any{cards[0]}, "23001"},
		{"reuse retired ID", "INSERT INTO cards SELECT (jsonb_populate_record(NULL::cards, to_jsonb(c) || jsonb_build_object('id', ?::uuid))).* FROM cards c WHERE id = ?", []any{retired, cards[1]}, "23514"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := api.db.Exec(tc.sql, tc.args...).Error
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, tc.code, pgErr.Code)
		})
	}
	resp := api.Get("/catalog/cards?cardId=" + retired.String())
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var body cardsEnvelope
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	require.Len(t, body.Data, 1)
	assert.Equal(t, cards[0], body.Data[0].ID)
}

func TestCardAliasConcurrentReuse(t *testing.T) {
	api := newTestAPI(t)
	card := newTestCards(t, 1)[0]
	for _, aliasFirst := range []bool{true, false} {
		name := "Card insert first"
		if aliasFirst {
			name = "alias insert first"
		}
		t.Run(name, func(t *testing.T) {
			id := uuid.New()
			aliasSQL := "INSERT INTO card_id_aliases (retired_id, card_id) VALUES (?, ?)"
			cardSQL := "INSERT INTO cards SELECT (jsonb_populate_record(NULL::cards, to_jsonb(c) || jsonb_build_object('id', ?::uuid))).* FROM cards c WHERE id = ?"
			firstSQL, secondSQL := cardSQL, aliasSQL
			if aliasFirst {
				firstSQL, secondSQL = aliasSQL, cardSQL
			}
			first := api.db.Begin()
			require.NoError(t, first.Error)
			t.Cleanup(func() { require.NoError(t, first.Rollback().Error) })
			require.NoError(t, first.Exec(firstSQL, id, card).Error)
			second := api.db.Begin()
			require.NoError(t, second.Error)
			t.Cleanup(func() { require.NoError(t, second.Rollback().Error) })
			require.NoError(t, second.Exec("SET LOCAL lock_timeout = '100ms'").Error)
			require.NoError(t, second.Exec(cardSQL, uuid.New(), card).Error, "unrelated Card IDs must not share the lock")
			err := second.Exec(secondSQL, id, card).Error
			var pgErr *pgconn.PgError
			require.ErrorAs(t, err, &pgErr)
			assert.Equal(t, "55P03", pgErr.Code, "the competing write must wait for the identity lock")
		})
	}
}

func TestRetiredCardAdmin(t *testing.T) {
	api := newTestAPIWithAdmins(t, []string{adminEmail})
	c := api.seedAdminCatalog(t)
	_, created := createCard(t, api, c, c.cardBody("001", "Pikachu", "Pokémon"))
	retired := persistCardAlias(t, api, created.Data.ID)
	_, updated := updateCard(t, api, c, retired, c.editBody("Updated", "Pokémon"))
	assert.Equal(t, created.Data.ID, updated.Data.ID)
	assert.Equal(t, "Updated", updated.Data.Name)
	resp := api.Put("/admin/cards/"+retired.String(), bearer(api.newUserToken(t)), c.editBody("Unauthorized", "Pokémon"))
	assert.Equal(t, http.StatusNotFound, resp.Code)
}

func TestRetiredCardReprints(t *testing.T) {
	api := newTestAPI(t)
	token := api.newUserToken(t)
	name := "Alias " + uuid.NewString()
	set := api.newReprintSet(t, nil, true)
	source := api.newNamedCard(t, set, name)
	target := api.newNamedCard(t, set, name)
	api.storeEmbeddingFrom(t, source, "catalog", planar(0))
	api.storeEmbeddingFrom(t, target, "catalog", planar(1))
	retired := persistCardAlias(t, api, source)
	code, result := api.reprints(t, token, reprintQuery(0, retired))
	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, []uuid.UUID{target}, summaryIDs(result.Cards))
	excluded := persistCardAlias(t, api, target)
	code, result = api.reprints(t, token, reprintQuery(0, retired, excluded))
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, result.Cards)
	hiddenSet := api.newReprintSet(t, nil, false)
	hidden := api.newNamedCard(t, hiddenSet, name)
	api.storeEmbeddingFrom(t, hidden, "catalog", planar(0))
	hiddenAlias := persistCardAlias(t, api, hidden)
	code, result = api.reprints(t, token, reprintQuery(0, hiddenAlias))
	require.Equal(t, http.StatusOK, code)
	assert.Empty(t, result.Cards)
}
