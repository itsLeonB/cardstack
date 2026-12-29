package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type collectionEnvelope struct {
	Data struct {
		ID           string `json:"id"`
		Title        string `json:"title"`
		Description  string `json:"description"`
		MaxCardCount int    `json:"maxCardCount"`
	} `json:"data"`
}

type collectionListEnvelope struct {
	Data []struct {
		ID    string `json:"id"`
		Title string `json:"title"`
	} `json:"data"`
}

// TestCollectionsFlow covers the CRUD happy path plus the unauthenticated
// and cross-user failures; branch-level cases live in the unit tests.
func TestCollectionsFlow(t *testing.T) {
	api := newTestAPI(t)

	owner := api.newUserToken(t)
	other := api.newUserToken(t)

	// Unauthenticated requests are rejected.
	resp := api.Get("/collections")
	assert.Equal(t, http.StatusUnauthorized, resp.Code, resp.Body.String())

	limit := 100
	createResp := api.Post("/collections", bearer(owner), map[string]any{
		"title":        "Base Set Binder",
		"description":  "My original cards",
		"maxCardCount": limit,
	})
	require.Equal(t, http.StatusCreated, createResp.Code, createResp.Body.String())
	var created collectionEnvelope
	require.NoError(t, json.Unmarshal(createResp.Body.Bytes(), &created))
	assert.Equal(t, "Base Set Binder", created.Data.Title)
	assert.Equal(t, "My original cards", created.Data.Description)
	assert.Equal(t, limit, created.Data.MaxCardCount)
	id := created.Data.ID
	newerID := newPlainCollection(t, api, owner, 0)

	// The owner's list is newest first.
	listResp := api.Get("/collections", bearer(owner))
	require.Equal(t, http.StatusOK, listResp.Code, listResp.Body.String())
	var ownerList collectionListEnvelope
	require.NoError(t, json.Unmarshal(listResp.Body.Bytes(), &ownerList))
	var ownerIDs []string
	for _, c := range ownerList.Data {
		ownerIDs = append(ownerIDs, c.ID)
	}
	assert.Equal(t, []string{newerID, id}, ownerIDs)
	require.Len(t, ownerList.Data, 2)
	assert.Equal(t, "Base Set Binder", ownerList.Data[1].Title)

	// The other user's list does not include it.
	otherListResp := api.Get("/collections", bearer(other))
	require.Equal(t, http.StatusOK, otherListResp.Code, otherListResp.Body.String())
	var otherList collectionListEnvelope
	require.NoError(t, json.Unmarshal(otherListResp.Body.Bytes(), &otherList))
	for _, c := range otherList.Data {
		assert.NotEqual(t, id, c.ID)
	}

	// The owner can view it.
	resp = api.Get("/collections/"+id, bearer(owner))
	assert.Equal(t, http.StatusOK, resp.Code, resp.Body.String())

	// The other user gets 404, not 403, on every verb: existence isn't leaked.
	resp = api.Get("/collections/"+id, bearer(other))
	assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	resp = api.Put("/collections/"+id, bearer(other), map[string]any{"title": "Hijacked"})
	assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	resp = api.Delete("/collections/"+id, bearer(other))
	assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())

	// The owner can edit it.
	updateResp := api.Put("/collections/"+id, bearer(owner), map[string]any{
		"title":        "Renamed Binder",
		"description":  "updated description",
		"maxCardCount": 0,
	})
	require.Equal(t, http.StatusOK, updateResp.Code, updateResp.Body.String())
	var updated collectionEnvelope
	require.NoError(t, json.Unmarshal(updateResp.Body.Bytes(), &updated))
	assert.Equal(t, "Renamed Binder", updated.Data.Title)
	assert.Equal(t, "updated description", updated.Data.Description)
	assert.Zero(t, updated.Data.MaxCardCount, "sending 0 should clear the limit")

	// The owner can delete it (hard delete, no undo).
	resp = api.Delete("/collections/"+id, bearer(owner))
	assert.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())

	// It's gone for good.
	resp = api.Get("/collections/"+id, bearer(owner))
	assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
}
