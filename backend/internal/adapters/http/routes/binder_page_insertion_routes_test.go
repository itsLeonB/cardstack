package routes

import (
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBinderPageInsertionRetriesReturnOriginalResult(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 2, 1, 1))
	operationID := uuid.NewString()
	body := map[string]any{"operationId": operationID, "expectedLeafCount": 1, "page": 1, "placement": "before", "reserveLastPage": true}
	path := binderPath(id) + "/pages"

	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() {
			<-start
			responses <- api.Post(path, bearer(owner), body)
		}()
	}
	close(start)
	for range 2 {
		resp := <-responses
		require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
		var got binderLayoutEnvelope
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &got))
		assert.Equal(t, binderLayoutJSON{Rows: 1, Columns: 1, LeafCount: 2, Capacity: 4}, got.Data)
	}
	assert.Equal(t, "empty", getPage(t, api, owner, id, 2).Data.Slots[0].State)
	assert.Equal(t, "unidentified", getPage(t, api, owner, id, 3).Data.Slots[0].State)
	resp := api.Post(binderPath(id)+"/leaves", bearer(owner), map[string]any{"leaf": 2, "placement": "after"})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	for _, resp := range []*httptest.ResponseRecorder{api.Post(path, bearer(owner), body)} {
		require.Contains(t, []int{http.StatusCreated, http.StatusOK}, resp.Code, resp.Body.String())
		var got binderLayoutEnvelope
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &got))
		assert.Equal(t, binderLayoutJSON{Rows: 1, Columns: 1, LeafCount: 2, Capacity: 4}, got.Data, "return the saved result, not the current layout")
	}
	assert.Equal(t, 3, getPage(t, api, owner, id, 1).Data.Layout.LeafCount)
	assert.Equal(t, http.StatusNotFound, api.Post(path, bearer(other), body).Code)
}

func TestBinderPageInsertionReplaySurvivesBinderRemoval(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	body := map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 1, "page": 1, "placement": "before"}
	path := binderPath(id) + "/pages"
	original := api.Post(path, bearer(owner), body)
	require.Equal(t, http.StatusCreated, original.Code, original.Body.String())
	removed := api.Delete(binderPath(id), bearer(owner))
	require.Equal(t, http.StatusNoContent, removed.Code, removed.Body.String())

	replayed := api.Post(path, bearer(owner), body)
	require.Equal(t, http.StatusCreated, replayed.Code, replayed.Body.String())
	var before, after binderLayoutEnvelope
	require.NoError(t, json.Unmarshal(original.Body.Bytes(), &before))
	require.NoError(t, json.Unmarshal(replayed.Body.Bytes(), &after))
	assert.Equal(t, before.Data, after.Data)
	assert.Equal(t, http.StatusNotFound, api.Get(binderPath(id)+"/pages/1", bearer(owner)).Code, "replay must not recreate the Layout")
	assert.Equal(t, http.StatusNotFound, api.Post(path, bearer(other), body).Code)
}

func TestBinderPageInsertionConflictsDoNotChangeSavedContents(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 1, 1, 1))
	operationID := uuid.NewString()
	path := binderPath(id) + "/pages"
	body := map[string]any{"operationId": operationID, "expectedLeafCount": 1, "page": 1, "placement": "before", "reserveLastPage": true}
	resp := api.Post(path, bearer(owner), body)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	before := []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2), getPage(t, api, owner, id, 3), getPage(t, api, owner, id, 4)}
	for _, tt := range []struct {
		field string
		value any
	}{
		{"page", 2}, {"placement", "after"}, {"reserveLastPage", false}, {"expectedLeafCount", 2},
	} {
		t.Run(tt.field, func(t *testing.T) {
			changed := maps.Clone(body)
			changed[tt.field] = tt.value
			resp := api.Post(path, bearer(owner), changed)
			require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
			assert.Contains(t, resp.Body.String(), "binder_page_insertion_conflict")
		})
	}
	stale := maps.Clone(body)
	stale["operationId"] = uuid.NewString()
	resp = api.Post(path, bearer(owner), stale)
	require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
	assert.Contains(t, resp.Body.String(), "binder_capacity_changed")
	assert.Equal(t, before, []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2), getPage(t, api, owner, id, 3), getPage(t, api, owner, id, 4)})
	stale["expectedLeafCount"] = 2
	resp = api.Post(path, bearer(owner), stale)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	assert.Equal(t, 3, getPage(t, api, owner, id, 1).Data.Layout.LeafCount, "a refused request must not leave a receipt")
	assert.Equal(t, "unidentified", getPage(t, api, owner, id, 3).Data.Slots[0].State)
	second := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, second, 1, 1, 1)
	resp = api.Post(binderPath(second)+"/pages", bearer(owner), body)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String(), "operation IDs are scoped to a Collection")
}

func TestBinderPageInsertionRequiresOperationAndCapacity(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	for _, tt := range []struct {
		name   string
		body   map[string]any
		status int
	}{
		{"missing operation", map[string]any{"expectedLeafCount": 1, "page": 1, "placement": "before"}, http.StatusUnprocessableEntity},
		{"nil operation", map[string]any{"operationId": uuid.Nil.String(), "expectedLeafCount": 1, "page": 1, "placement": "before"}, http.StatusBadRequest},
		{"missing capacity", map[string]any{"operationId": uuid.NewString(), "page": 1, "placement": "before"}, http.StatusUnprocessableEntity},
		{"zero capacity", map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 0, "page": 1, "placement": "before"}, http.StatusUnprocessableEntity},
		{"large capacity", map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 101, "page": 1, "placement": "before"}, http.StatusUnprocessableEntity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := api.Post(binderPath(id)+"/pages", bearer(owner), tt.body)
			assert.Equal(t, tt.status, resp.Code, resp.Body.String())
		})
	}
	assert.Equal(t, 1, getPage(t, api, owner, id, 1).Data.Layout.LeafCount)
}
