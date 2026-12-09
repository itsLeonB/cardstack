package routes

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func resolveConfirmation(api testAPI, token, id string, page int, operationID string) *httptest.ResponseRecorder {
	return api.Post(binderPath(id)+"/pages/"+strconv.Itoa(page)+"/confirmations/"+operationID+"/resolve", bearer(token))
}

func confirmationOutcome(t *testing.T, resp *httptest.ResponseRecorder, outcome string) *dto.BinderPageReplaceResult {
	t.Helper()
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var env struct {
		Data struct {
			Outcome string                       `json:"outcome"`
			Result  *dto.BinderPageReplaceResult `json:"result"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &env))
	require.Equal(t, outcome, env.Data.Outcome)
	if outcome == "not-saved" {
		assert.Nil(t, env.Data.Result)
	} else {
		require.NotNil(t, env.Data.Result)
	}
	return env.Data.Result
}

func TestBinderPageConfirmationSavedResultDoesNotRewriteNewerSlots(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	version := getPage(t, api, owner, id, 1).Data.Version
	cards := newTestCards(t, 2)
	operationID := uuid.NewString()
	original := decodeReplacePage(t, confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(cards[0])))
	decodeBinderPage(t, placeCardAt(api, owner, id, 1, 1, 1, cards[1]))
	// The client lost the first response. Recovery must read the receipt, not the current Page.
	resolved := confirmationOutcome(t, resolveConfirmation(api, owner, id, 1, operationID), "saved")
	assert.Equal(t, original, *resolved)
	for range 2 {
		assert.Equal(t, original, decodeReplacePage(t, confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(cards[0]))))
	}
	assert.Equal(t, cards[1].String(), getPage(t, api, owner, id, 1).Data.Slots[0].Card.ID)
	assert.Equal(t, 0, masterQuantity(t, api, owner, cards[0]))
	assert.Equal(t, 1, masterQuantity(t, api, owner, cards[1]))
	requireEntriesMatchSlots(t, api, id)
	for _, response := range []*httptest.ResponseRecorder{
		confirmPageVersion(api, owner, id, 1, operationID, version, emptySlot()),
		confirmPageVersion(api, owner, id, 2, operationID, version, cardSlot(cards[0])),
		resolveConfirmation(api, owner, id, 2, operationID),
	} {
		require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), "binder_page_confirmation_conflict")
	}
	for _, response := range []*httptest.ResponseRecorder{
		confirmPageVersion(api, other, id, 1, operationID, version, cardSlot(cards[0])),
		resolveConfirmation(api, other, id, 1, operationID),
	} {
		assert.Equal(t, http.StatusNotFound, response.Code, response.Body.String())
	}
	inserted := api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{
		"operationId": uuid.NewString(), "expectedLeafCount": 1, "page": 1, "placement": "before",
	})
	require.Equal(t, http.StatusCreated, inserted.Code, inserted.Body.String())
	current := getPage(t, api, owner, id, 1).Data
	assert.NotEqual(t, version, current.Version)
	assert.Equal(t, original, decodeReplacePage(t, confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(cards[0]))))
	response := confirmPageVersion(api, owner, id, 1, operationID, current.Version, cardSlot(cards[0]))
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_confirmation_conflict")
	assert.Equal(t, "empty", getPage(t, api, owner, id, 1).Data.Slots[0].State)
	assert.Equal(t, cards[1].String(), getPage(t, api, owner, id, 2).Data.Slots[0].Card.ID)
	// Removing the Layout must not remove or hide a committed receipt.
	decodeReplacePage(t, replacePageAt(api, owner, id, 2, emptySlot()))
	removed := api.Delete(binderPath(id), bearer(owner))
	require.Equal(t, http.StatusNoContent, removed.Code, removed.Body.String())
	assert.Equal(t, original, *confirmationOutcome(t, resolveConfirmation(api, owner, id, 1, operationID), "saved"))
	assert.Equal(t, original, decodeReplacePage(t, confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(cards[0]))))
	assert.Equal(t, http.StatusNotFound, api.Get(binderPath(id)+"/pages/1", bearer(owner)).Code)
}

func TestBinderPageConfirmationResolveFencesLateWrite(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	version := getPage(t, api, owner, id, 1).Data.Version
	card := newTestCards(t, 1)[0]
	operationID := uuid.NewString()
	// Another owner cannot create a cancellation receipt either.
	require.Equal(t, http.StatusNotFound, resolveConfirmation(api, other, id, 1, operationID).Code)
	for range 2 {
		confirmationOutcome(t, resolveConfirmation(api, owner, id, 1, operationID), "not-saved")
	}
	decodeBinderPage(t, placeCardAt(api, owner, id, 1, 1, 1, card))
	for range 2 {
		response := confirmPageVersion(api, owner, id, 1, operationID, version, unidentifiedSlot())
		require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
		assert.Contains(t, response.Body.String(), "binder_page_confirmation_cancelled")
	}
	assert.Equal(t, card.String(), getPage(t, api, owner, id, 1).Data.Slots[0].Card.ID)
	assert.Equal(t, 1, masterQuantity(t, api, owner, card))
	requireEntriesMatchSlots(t, api, id)
	// A fresh attempt can still write the same Page.
	decodeReplacePage(t, confirmPageVersion(api, owner, id, 1, uuid.NewString(), version, unidentifiedSlot()))
	assert.Equal(t, 0, masterQuantity(t, api, owner, card))
}

func TestBinderPageConfirmationConcurrentPutAndResolve(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	version := getPage(t, api, owner, id, 1).Data.Version
	card := newTestCards(t, 1)[0]
	for range 6 {
		decodeReplacePage(t, replacePageAt(api, owner, id, 1, emptySlot()))
		operationID := uuid.NewString()
		start := make(chan struct{})
		put, resolve := make(chan *httptest.ResponseRecorder, 1), make(chan *httptest.ResponseRecorder, 1)
		go func() { <-start; put <- confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(card)) }()
		go func() { <-start; resolve <- resolveConfirmation(api, owner, id, 1, operationID) }()
		close(start)
		written, resolved := <-put, <-resolve
		if written.Code == http.StatusOK {
			result := decodeReplacePage(t, written)
			assert.Equal(t, result, *confirmationOutcome(t, resolved, "saved"))
			assert.Equal(t, card.String(), getPage(t, api, owner, id, 1).Data.Slots[0].Card.ID)
			assert.Equal(t, 1, masterQuantity(t, api, owner, card))
		} else {
			require.Equal(t, http.StatusConflict, written.Code, written.Body.String())
			assert.Contains(t, written.Body.String(), "binder_page_confirmation_cancelled")
			confirmationOutcome(t, resolved, "not-saved")
			assert.Equal(t, "empty", getPage(t, api, owner, id, 1).Data.Slots[0].State)
			assert.Equal(t, 0, masterQuantity(t, api, owner, card))
		}
		requireEntriesMatchSlots(t, api, id)
	}
}

func TestBinderPageConfirmationReceiptFailureRollsBackSlotsAndInventory(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	version := getPage(t, api, owner, id, 1).Data.Version
	cards := newTestCards(t, 2)
	decodeBinderPage(t, placeCardAt(api, owner, id, 1, 1, 1, cards[0]))
	before := getPage(t, api, owner, id, 1)
	callback := api.db.Callback().Create()
	require.NoError(t, callback.After("gorm:create").Register("fail-confirmation", func(tx *gorm.DB) {
		if tx.Statement.Table == "binder_page_confirmations" {
			assert.Error(t, tx.AddError(errors.New("receipt write failed")))
		}
	}))
	t.Cleanup(func() { assert.NoError(t, callback.Remove("fail-confirmation")) })
	operationID := uuid.NewString()
	response := confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(cards[1]))
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.Equal(t, before, getPage(t, api, owner, id, 1))
	assert.Equal(t, 1, masterQuantity(t, api, owner, cards[0]))
	assert.Equal(t, 0, masterQuantity(t, api, owner, cards[1]))
	requireEntriesMatchSlots(t, api, id)
	require.NoError(t, callback.Remove("fail-confirmation"))
	confirmationOutcome(t, resolveConfirmation(api, owner, id, 1, operationID), "not-saved")
	response = confirmPageVersion(api, owner, id, 1, operationID, version, cardSlot(cards[1]))
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "binder_page_confirmation_cancelled")
	assert.Equal(t, before, getPage(t, api, owner, id, 1))
}

func TestBinderPageConfirmationRejectsNilOperationID(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	version := getPage(t, api, owner, id, 1).Data.Version
	for _, response := range []*httptest.ResponseRecorder{
		confirmPageVersion(api, owner, id, 1, uuid.Nil.String(), version, unidentifiedSlot()),
		resolveConfirmation(api, owner, id, 1, uuid.Nil.String()),
	} {
		assert.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	}
	response := api.Put(binderPath(id)+"/pages/1", bearer(owner), map[string]any{
		"operationId": uuid.NewString(), "slots": []map[string]any{unidentifiedSlot()},
	})
	require.Equal(t, http.StatusBadRequest, response.Code, response.Body.String())
	assert.Contains(t, response.Body.String(), "expectedVersion")
	assert.Equal(t, "empty", getPage(t, api, owner, id, 1).Data.Slots[0].State)
	// Absence remains the legacy write, not a shared nil-UUID receipt.
	decodeReplacePage(t, replacePageAt(api, owner, id, 1, unidentifiedSlot()))
	decodeReplacePage(t, replacePageAt(api, owner, id, 1, emptySlot()))
	assert.Equal(t, "empty", getPage(t, api, owner, id, 1).Data.Slots[0].State)
}
