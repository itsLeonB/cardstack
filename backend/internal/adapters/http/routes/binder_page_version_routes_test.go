package routes

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func confirmPageVersion(api testAPI, token, id string, page int, operationID, version string, slots ...map[string]any) *httptest.ResponseRecorder {
	return api.Put(binderPath(id)+"/pages/"+strconv.Itoa(page), bearer(token), map[string]any{
		"operationId": operationID, "expectedVersion": version, "slots": slots,
	})
}

func TestBinderPageVersionFollowsEmptyPagesAcrossInsertion(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 2)
	before := []binderPageBody{
		getPage(t, api, owner, id, 1).Data, getPage(t, api, owner, id, 2).Data,
		getPage(t, api, owner, id, 3).Data, getPage(t, api, owner, id, 4).Data,
	}
	response := api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{
		"operationId": uuid.NewString(), "expectedLeafCount": 2, "page": 1, "placement": "after", "reserveLastPage": true,
	})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	card := newTestCards(t, 1)[0]
	response = confirmPageVersion(api, owner, id, 2, uuid.NewString(), before[1].Version, cardSlot(card))
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	assert.Equal(t, "empty", getPage(t, api, owner, id, 2).Data.Slots[0].State)
	assert.Equal(t, 0, masterQuantity(t, api, owner, card))
	assert.NotEmpty(t, before[0].Version)
	assert.Equal(t, before[0].Version, getPage(t, api, owner, id, 1).Data.Version)
	assert.NotEqual(t, before[1].Version, getPage(t, api, owner, id, 2).Data.Version)
	for page := 2; page <= 4; page++ {
		assert.Equal(t, before[page-1].Version, getPage(t, api, owner, id, page+1).Data.Version, "even empty Pages keep their identity")
	}
	decodeReplacePage(t, confirmPageVersion(api, owner, id, 3, uuid.NewString(), before[1].Version, cardSlot(card)))
	assert.Equal(t, card.String(), getPage(t, api, owner, id, 3).Data.Slots[0].Card.ID)
	assert.Equal(t, 1, masterQuantity(t, api, owner, card))
}

func TestBinderPageVersionSurvivesLeafMovesButRefusesOldAddress(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 3)
	unchanged := getPage(t, api, owner, id, 1).Data.Version
	version := getPage(t, api, owner, id, 5).Data.Version
	response := api.Post(binderPath(id)+"/leaves", bearer(owner), map[string]any{"leaf": 2, "placement": "before"})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	assert.Equal(t, version, getPage(t, api, owner, id, 7).Data.Version)
	response = confirmPageVersion(api, owner, id, 5, uuid.NewString(), version, unidentifiedSlot())
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	decodeReplacePage(t, confirmPageVersion(api, owner, id, 7, uuid.NewString(), version, unidentifiedSlot()))
	response = api.Delete(binderPath(id)+"/leaves/2", bearer(owner))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, version, getPage(t, api, owner, id, 5).Data.Version)
	assert.Equal(t, "unidentified", getPage(t, api, owner, id, 5).Data.Slots[0].State)
	response = confirmPageVersion(api, owner, id, 7, uuid.NewString(), version, emptySlot())
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	assert.Equal(t, unchanged, getPage(t, api, owner, id, 1).Data.Version)
	decodeReplacePage(t, confirmPageVersion(api, owner, id, 1, uuid.NewString(), unchanged, unidentifiedSlot()))
}

func TestBinderPageVersionRefusesChangedGridAndRecreatedBinder(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 2, 1)
	version := getPage(t, api, owner, id, 1).Data.Version
	response := api.Put(binderPath(id)+"/layout", bearer(owner), map[string]any{"rows": 2, "columns": 1})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	response = confirmPageVersion(api, owner, id, 1, uuid.NewString(), version, emptySlot(), emptySlot())
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	response = api.Delete(binderPath(id), bearer(owner))
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	response = confirmPageVersion(api, owner, id, 1, uuid.NewString(), version, emptySlot(), emptySlot())
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	createBinder(t, api, owner, id, 1, 2, 1)
	response = confirmPageVersion(api, owner, id, 1, uuid.NewString(), version, unidentifiedSlot(), unidentifiedSlot())
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	current := getPage(t, api, owner, id, 1).Data
	assert.NotEqual(t, version, current.Version)
	for _, slot := range current.Slots {
		assert.Equal(t, "empty", slot.State)
	}
}

func TestBinderPageVersionRefusesMoveAfterNotSavedRecovery(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	card := newTestCards(t, 1)[0]
	decodeBinderPage(t, placeCardAt(api, owner, id, 1, 1, 1, card))
	version := getPage(t, api, owner, id, 1).Data.Version
	cancelled := uuid.NewString()
	confirmationOutcome(t, resolveConfirmation(api, owner, id, 1, cancelled), "not-saved")
	response := api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{
		"operationId": uuid.NewString(), "expectedLeafCount": 1, "page": 1, "placement": "before",
	})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	before := []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2)}
	response = confirmPageVersion(api, owner, id, 1, uuid.NewString(), version, unidentifiedSlot())
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_changed")
	assert.Equal(t, before, []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2)})
	assert.Equal(t, 1, masterQuantity(t, api, owner, card))
	requireEntriesMatchSlots(t, api, id)
}
