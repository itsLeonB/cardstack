package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSharedInventoryComparisonIsPrivateToVerifiedViewer(t *testing.T) {
	api := newTestAPI(t)
	owner, viewer, other := newSharedOwner(t, api), newSharedOwner(t, api), newSharedOwner(t, api)
	cards := seedSharedSet(t, api, true, "Pokémon", "needs-"+uuid.NewString(), 5).cards
	stock := createCollection(t, api, owner, "Owner private storage")
	owned := createCollection(t, api, viewer, "Viewer private storage")
	for _, card := range cards {
		addSharedEntry(t, api, owner, stock, card, 1)
	}
	addSharedEntry(t, api, viewer, owned, cards[0], 2)
	addSharedEntry(t, api, viewer, owned, cards[2], 4)
	addSharedEntry(t, api, viewer, owned, cards[3], 5)
	for _, card := range cards[:4] {
		addWishlistItem(t, api, viewer.token, viewer.email, card, 4)
	}

	// A real Trade supplies the third owned copy through Trade Inbox.
	trade := createTrade(t, api, owner.token)
	require.Equal(t, http.StatusOK, joinTrade(api, viewer.token, trade).Code)
	offerTradeCard(t, api, owner.token, trade, stock, cards[0].String(), 1)
	lockTrade(t, api, owner.token, viewer.token, trade)
	require.Equal(t, http.StatusOK, confirmTrade(api, owner.token, trade).Code)
	require.Equal(t, http.StatusOK, confirmTrade(api, viewer.token, trade).Code)
	addSharedEntry(t, api, owner, stock, cards[0], 1)

	base := inventorySharedPath(shareInventory(t, api, owner)) + "/entries"
	read := func(token, query string) []dto.InventoryItem {
		t.Helper()
		var headers []any
		if token != "" {
			headers = append(headers, bearer(token))
		}
		resp := api.Get(base+query, headers...)
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		assert.Equal(t, "private, no-store", resp.Header().Get("Cache-Control"))
		assert.Equal(t, "Authorization", resp.Header().Get("Vary"))
		if token == "" || token == owner.token {
			assert.NotContains(t, resp.Body.String(), "viewerNeededQuantity")
		}
		for _, secret := range []string{owner.email, viewer.email, stock, owned, "viewerOwnedQuantity", "wantedQuantity", "positions", "collection"} {
			assert.NotContains(t, resp.Body.String(), secret)
		}
		var out struct {
			Data []dto.InventoryItem `json:"data"`
			Meta dto.PaginationMeta  `json:"meta"`
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
		assert.Equal(t, len(out.Data), out.Meta.Total)
		return out.Data
	}

	items := read(viewer.token, "")
	require.Len(t, items, 5, "comparison does not filter the default view")
	for i, want := range []int{1, 4, 0, 0, 0} {
		assert.Equal(t, cards[i], items[i].Card.ID)
		assert.Equal(t, 1, items[i].Quantity)
		require.NotNil(t, items[i].ViewerNeededQuantity)
		assert.Equal(t, want, *items[i].ViewerNeededQuantity)
	}
	filtered := read(viewer.token, "?onMyWishlist=true&limit=100")
	require.Len(t, filtered, 2)
	assert.Equal(t, cards[0], filtered[0].Card.ID)
	assert.Equal(t, cards[1], filtered[1].Card.ID, "needed four is not capped by the owner's one copy")

	// A distinct viewer gets their own comparison, never the previous visitor's.
	addWishlistItem(t, api, other.token, other.email, cards[1], 9)
	otherItems := read(other.token, "?onMyWishlist=true")
	require.Len(t, otherItems, 1)
	require.NotNil(t, otherItems[0].ViewerNeededQuantity)
	assert.Equal(t, 9, *otherItems[0].ViewerNeededQuantity)
	for _, token := range []string{"", owner.token} {
		for _, query := range []string{"", "?onMyWishlist=true&viewerProfileId=" + api.profileSlug(t, viewer.email)} {
			items := read(token, query)
			require.Len(t, items, 5)
			for _, item := range items {
				assert.Nil(t, item.ViewerNeededQuantity)
			}
		}
	}
	collection := shareCollection(t, api, owner, stock)
	for _, path := range []string{
		"/inventory/cards",
		"/collections/" + owned + "/entries",
		sharedPath(api.profileSlug(t, owner.email), *collection.Data.Slug) + "/entries",
	} {
		t.Run(path, func(t *testing.T) {
			resp := api.Get(path, bearer(viewer.token))
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			assert.NotContains(t, resp.Body.String(), "viewerNeededQuantity")
		})
	}
	// Pagination applies after the comparison filter, including its total.
	page := api.Get(base+"?onMyWishlist=true&limit=1&page=2", bearer(viewer.token))
	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	var paged struct {
		Data []dto.InventoryItem `json:"data"`
		Meta dto.PaginationMeta  `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(page.Body.Bytes(), &paged))
	require.Len(t, paged.Data, 1)
	assert.Equal(t, cards[1], paged.Data[0].Card.ID)
	assert.Equal(t, 2, paged.Meta.Total)
	invalid := api.Get(base+"?onMyWishlist=true", bearer("invalid"))
	assert.Equal(t, http.StatusUnauthorized, invalid.Code)

	// Revocation also covers the personalized and filtered forms of the link.
	require.Equal(t, http.StatusNoContent, api.Delete("/inventory/share", bearer(owner.token)).Code)
	assert.Equal(t, http.StatusNotFound, api.Get(base+"?onMyWishlist=true", bearer(viewer.token)).Code)
}

func TestSharedInventoryEmptyAndFulfilledWishlistHaveNoMatches(t *testing.T) {
	api := newTestAPI(t)
	owner, viewer := newSharedOwner(t, api), newSharedOwner(t, api)
	card := seedSharedSet(t, api, true, "Pokémon", "empty-needs-"+uuid.NewString(), 1).cards[0]
	stock := createCollection(t, api, owner, "Stock")
	addSharedEntry(t, api, owner, stock, card, 2)
	base := inventorySharedPath(shareInventory(t, api, owner)) + "/entries"
	for _, state := range []string{"empty", "fulfilled"} {
		t.Run(state, func(t *testing.T) {
			if state == "fulfilled" {
				owned := createCollection(t, api, viewer, "Owned")
				addSharedEntry(t, api, viewer, owned, card, 4)
				addWishlistItem(t, api, viewer.token, viewer.email, card, 4)
			}
			resp := api.Get(base+"?onMyWishlist=true", bearer(viewer.token))
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			var out struct {
				Data []dto.InventoryItem `json:"data"`
				Meta dto.PaginationMeta  `json:"meta"`
			}
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
			assert.Empty(t, out.Data)
			assert.Zero(t, out.Meta.Total)
			all := api.Get(base, bearer(viewer.token))
			require.Equal(t, http.StatusOK, all.Code, all.Body.String())
			require.NoError(t, json.Unmarshal(all.Body.Bytes(), &out))
			require.Len(t, out.Data, 1, "clearing the filter restores all holdings")
			require.NotNil(t, out.Data[0].ViewerNeededQuantity)
			assert.Zero(t, *out.Data[0].ViewerNeededQuantity)
		})
	}
}
