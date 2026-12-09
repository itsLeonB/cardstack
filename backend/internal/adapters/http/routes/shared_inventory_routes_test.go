package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type inventoryShareEnvelope struct {
	Data struct {
		ProfileSlug string `json:"profileSlug"`
		Slug        string `json:"slug"`
	} `json:"data"`
}

func shareInventory(t *testing.T, api testAPI, owner sharedOwner) inventoryShareEnvelope {
	t.Helper()
	resp := api.Post("/inventory/share", bearer(owner.token))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var out inventoryShareEnvelope
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &out))
	require.NotEmpty(t, out.Data.Slug)
	return out
}

func inventorySharedPath(share inventoryShareEnvelope) string {
	return "/shared/" + share.Data.ProfileSlug + "/inventory/" + share.Data.Slug
}

func TestInventorySharingIsOwnerScopedAndRevocable(t *testing.T) {
	api := newTestAPI(t)
	owner, stranger := newSharedOwner(t, api), newSharedOwner(t, api)
	resp := api.Get("/inventory/share", bearer(owner.token))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var initial inventoryShareEnvelope
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &initial))
	assert.Empty(t, initial.Data.Slug, "sharing starts off")
	for _, call := range []func() int{
		func() int { return api.Get("/inventory/share").Code },
		func() int { return api.Post("/inventory/share").Code },
		func() int { return api.Delete("/inventory/share").Code },
	} {
		assert.Equal(t, http.StatusUnauthorized, call())
	}

	missing := api.Get("/shared/no-such-profile/inventory/no-such-link")
	require.Equal(t, http.StatusNotFound, missing.Code)
	private := api.Get("/shared/" + initial.Data.ProfileSlug + "/inventory/no-such-link")
	assert.Equal(t, wishlistMissShape(missing), wishlistMissShape(private))

	first := shareInventory(t, api, owner)
	assert.Equal(t, first, shareInventory(t, api, owner), "sharing twice keeps the link")
	base := inventorySharedPath(first)
	require.Equal(t, http.StatusOK, api.Get(base).Code)
	require.Equal(t, http.StatusOK, api.Get(base, bearer(stranger.token)).Code)
	assert.Equal(t, http.StatusUnauthorized, api.Get(base, "Authorization: Bearer invalid").Code)
	assert.Equal(t, http.StatusUnauthorized, api.Get(base+"/entries", "Authorization: Bearer invalid").Code)

	// The mutation has no owner selector: a stranger can only change their own state.
	require.Equal(t, http.StatusNoContent, api.Delete("/inventory/share", bearer(stranger.token)).Code)
	require.Equal(t, http.StatusOK, api.Get(base).Code)
	strangersLink := shareInventory(t, api, stranger)
	assert.NotEqual(t, first.Data.ProfileSlug, strangersLink.Data.ProfileSlug)
	require.Equal(t, http.StatusNoContent, api.Delete("/inventory/share", bearer(owner.token)).Code)
	for _, suffix := range []string{"", "/entries", "/entries?page=2&limit=1", "/entries?name=test"} {
		dead := api.Get(base + suffix)
		assert.Equal(t, wishlistMissShape(missing), wishlistMissShape(dead), suffix)
		assert.Equal(t, "private, no-store", dead.Header().Get("Cache-Control"))
	}
	second := shareInventory(t, api, owner)
	assert.NotEqual(t, first.Data.Slug, second.Data.Slug)
	assert.Equal(t, http.StatusNotFound, api.Get(base).Code)
	assert.Equal(t, http.StatusNotFound, api.Get(base+"/entries").Code)
	assert.Equal(t, http.StatusOK, api.Get(inventorySharedPath(second)).Code)
}
