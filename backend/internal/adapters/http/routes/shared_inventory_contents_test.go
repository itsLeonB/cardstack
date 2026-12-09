package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSharedInventoryLiveTotalsPrivacyAndPublication(t *testing.T) {
	api := newTestAPI(t)
	owner, donor := newSharedOwner(t, api), newSharedOwner(t, api)
	cards := seedSharedSet(t, api, true, "Pokémon", "inventory-"+uuid.NewString(), 2).cards
	ordinary := createCollection(t, api, owner, "Visible binder")
	private := createCollection(t, api, owner, "Secret shelf location")
	addSharedEntry(t, api, owner, ordinary, cards[0], 2)
	addSharedEntry(t, api, owner, private, cards[0], 3)
	addSharedEntry(t, api, owner, private, cards[1], 1)
	collectionLink := shareCollection(t, api, owner, ordinary)
	require.Equal(t, http.StatusOK, api.Post("/wishlist/share", bearer(owner.token)).Code)

	// Receive four more copies through a real executed Trade, not an invented inbox row.
	source := createCollection(t, api, donor, "Donor source")
	addSharedEntry(t, api, donor, source, cards[0], 4)
	trade := createTrade(t, api, donor.token)
	require.Equal(t, http.StatusOK, joinTrade(api, owner.token, trade).Code)
	offerTradeCard(t, api, donor.token, trade, source, cards[0].String(), 4)
	lockTrade(t, api, donor.token, owner.token, trade)
	require.Equal(t, http.StatusOK, confirmTrade(api, donor.token, trade).Code)
	confirmed := confirmTrade(api, owner.token, trade)
	require.Equal(t, http.StatusOK, confirmed.Code, confirmed.Body.String())
	inbox := decodeTradeView(t, confirmed).Data.InboxID
	require.NotNil(t, inbox)

	// Holdings can outlive a set's publication or become an unfinished Admin draft.
	hidden := seedSharedSet(t, api, false, "Hidden", "inventory-hidden-"+uuid.NewString(), 1).cards[0]
	draft := seedSharedSet(t, api, true, "Draft", "inventory-draft-"+uuid.NewString(), 1).cards[0]
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", draft).Updates(map[string]any{"updated_by": entity.SourceAdmin, "image_key": ""}).Error)
	for _, card := range []uuid.UUID{hidden, draft} {
		require.NoError(t, api.db.WithContext(t.Context()).Create(&entity.InventoryEntry{CollectionID: uuid.MustParse(private), CardID: card, Quantity: 90}).Error)
	}

	share := shareInventory(t, api, owner)
	base := inventorySharedPath(share)
	header := api.Get(base)
	require.Equal(t, http.StatusOK, header.Code, header.Body.String())
	var identity sharedWishlistHeaderEnvelope
	require.NoError(t, json.Unmarshal(header.Body.Bytes(), &identity))
	assert.Equal(t, "Test User", identity.Data.OwnerName)

	read := func(page string) sharedEntriesEnvelope {
		t.Helper()
		resp := api.Get(base + "/entries?limit=1&page=" + page)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		assert.Equal(t, "private, no-store", resp.Header().Get("Cache-Control"))
		assert.Equal(t, "Authorization", resp.Header().Get("Vary"))
		assert.Equal(t, "noindex, nofollow", resp.Header().Get("X-Robots-Tag"))
		for _, secret := range []string{owner.email, ordinary, private, inbox.String(), "Secret shelf location", "Visible binder", "collection", "positions", hidden.String(), draft.String()} {
			assert.NotContains(t, resp.Body.String(), secret)
			assert.NotContains(t, header.Body.String(), secret)
		}
		var out sharedEntriesEnvelope
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
		assert.Equal(t, 2, out.Meta.Total)
		return out
	}
	first, second := read("1"), read("2")
	require.Len(t, first.Data, 1)
	require.Len(t, second.Data, 1)
	assert.Equal(t, cards[0].String(), first.Data[0].Card.ID)
	assert.Equal(t, 9, first.Data[0].Quantity)
	assert.Equal(t, cards[1].String(), second.Data[0].Card.ID)
	assert.Equal(t, 1, second.Data[0].Quantity)

	// Moving the inbox into a private Collection changes storage, not the total.
	moved := api.Post("/collections/"+inbox.String()+"/entries/move", bearer(owner.token), map[string]any{"destinationId": private, "cardIds": []uuid.UUID{cards[0]}})
	require.Equal(t, http.StatusOK, moved.Code, moved.Body.String())
	assert.Equal(t, 9, read("1").Data[0].Quantity)
	updated := api.Put("/collections/"+private+"/entries/"+cards[0].String(), bearer(owner.token), map[string]any{"quantity": 8})
	require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
	assert.Equal(t, 10, read("1").Data[0].Quantity, "reload reads current holdings")

	require.Equal(t, http.StatusNoContent, api.Delete("/inventory/share", bearer(owner.token)).Code)
	assert.Equal(t, http.StatusOK, api.Get(sharedPath(share.Data.ProfileSlug, *collectionLink.Data.Slug)).Code)
	assert.Equal(t, http.StatusOK, api.Get("/shared/"+share.Data.ProfileSlug+"/wishlist").Code)
}

func TestSharedInventoryFacetsExposeOnlyPublishedOwnerHoldings(t *testing.T) {
	api := newTestAPI(t)
	owner, visitor := newSharedOwner(t, api), newSharedOwner(t, api)
	private := createCollection(t, api, owner, "Secret location")
	owned := seedSharedSet(t, api, true, "Owned category", "Owned tag", 1)
	outside := seedSharedSet(t, api, true, "Outside category", "Outside tag", 1)
	hidden := seedSharedSet(t, api, false, "Hidden category", "Hidden tag", 1)
	addSharedEntry(t, api, owner, private, owned.cards[0], 3)
	other := createCollection(t, api, visitor, "Visitor collection")
	addSharedEntry(t, api, visitor, other, outside.cards[0], 1)
	require.NoError(t, api.db.WithContext(t.Context()).Create(&entity.InventoryEntry{CollectionID: uuid.MustParse(private), CardID: hidden.cards[0], Quantity: 1}).Error)
	base := inventorySharedPath(shareInventory(t, api, owner))
	for name, auth := range map[string][]any{"guest": nil, "visitor": {bearer(visitor.token)}} {
		t.Run(name, func(t *testing.T) {
			resp := api.Get(base+"/facets", auth...)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			assert.Equal(t, "private, no-store", resp.Header().Get("Cache-Control"))
			assert.Equal(t, "Authorization", resp.Header().Get("Vary"))
			var out sharedFacetsEnvelope
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
			require.Len(t, out.Data.Categories, 1)
			assert.Equal(t, "Owned category", out.Data.Categories[0].Value)
			require.Len(t, out.Data.Rarities, 1)
			assert.Equal(t, owned.rarity, out.Data.Rarities[0].ID)
			for _, secret := range []string{owner.email, visitor.email, private, other, "Secret location", "Outside category", "Hidden category"} {
				assert.NotContains(t, resp.Body.String(), secret)
			}
		})
	}
	assert.Equal(t, http.StatusUnauthorized, api.Get(base+"/facets", "Authorization: Bearer invalid").Code)
	require.Equal(t, http.StatusNoContent, api.Delete("/inventory/share", bearer(owner.token)).Code)
	missing := api.Get("/shared/no-such-profile/inventory/no-such-link/facets")
	dead := api.Get(base + "/facets?category=Owned")
	assert.Equal(t, wishlistMissShape(missing), wishlistMissShape(dead))
	shareInventory(t, api, owner)
	assert.Equal(t, http.StatusNotFound, api.Get(base+"/facets").Code)
}

func TestSharedInventoryEmptyAndIndependentOfOtherSharing(t *testing.T) {
	api := newTestAPI(t)
	owner := newSharedOwner(t, api)
	id := createCollection(t, api, owner, "Private")
	share := shareInventory(t, api, owner)
	resp := api.Get(inventorySharedPath(share) + "/entries")
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var out sharedEntriesEnvelope
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
	assert.Empty(t, out.Data)
	assert.Zero(t, out.Meta.Total)
	assert.Equal(t, http.StatusNotFound, api.Get("/shared/"+share.Data.ProfileSlug+"/wishlist").Code)
	collection := api.Get("/collections/"+id, bearer(owner.token))
	require.Equal(t, http.StatusOK, collection.Code)
	var own sharedCollectionEnvelope
	require.NoError(t, json.Unmarshal(collection.Body.Bytes(), &own))
	assert.Nil(t, own.Data.Slug)
}
