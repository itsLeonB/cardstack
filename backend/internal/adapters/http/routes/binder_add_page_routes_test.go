package routes

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestBinderAddPageShiftsContentsWithoutChangingQuantities(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 2, 2, 2)
	cards := newTestCards(t, 2)
	decodeBinderPage(t, placeCardAt(api, owner, id, 1, 2, 1, cards[0]))
	decodeBinderPage(t, placeCardAt(api, owner, id, 2, 1, 2, cards[0]))
	decodeBinderPage(t, placeCardAt(api, owner, id, 3, 2, 2, cards[1]))
	decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 3, 1, 1))
	before := getPage(t, api, owner, id, 1)

	resp := api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 2, "page": 1, "placement": "after"})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var layout binderLayoutEnvelope
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &layout))
	assert.Equal(t, 2, layout.Data.LeafCount, "the empty final Page absorbs the shift")
	assert.Equal(t, before, getPage(t, api, owner, id, 1))
	for _, slot := range getPage(t, api, owner, id, 2).Data.Slots {
		assert.Equal(t, "empty", slot.State)
	}
	page := getPage(t, api, owner, id, 4).Data
	assert.Equal(t, "unidentified", page.Slots[0].State)
	require.NotNil(t, page.Slots[3].Card)
	assert.Equal(t, cards[1].String(), page.Slots[3].Card.ID)
	rows := listEntryRows(t, api, owner, id)
	quantity, positions := entryRow(t, rows, cards[0])
	assert.Equal(t, 2, quantity)
	assert.Equal(t, []dto.BinderSlotTarget{{Page: 1, Row: 2, Column: 1}, {Page: 3, Row: 1, Column: 2}}, positions)
	quantity, positions = entryRow(t, rows, cards[1])
	assert.Equal(t, 1, quantity)
	assert.Equal(t, []dto.BinderSlotTarget{{Page: 4, Row: 2, Column: 2}}, positions)
	assert.Equal(t, 2, masterQuantity(t, api, owner, cards[0]))
	assert.Equal(t, 1, masterQuantity(t, api, owner, cards[1]))
}

func TestBinderAddPagePositionsAndCapacity(t *testing.T) {
	for _, tt := range []struct {
		name      string
		page      int
		placement string
		last      string
		reserve   bool
		leaves    int
		cardPages []int
		lastPage  int
	}{
		{"before first with final Card", 1, "before", "card", false, 3, []int{2, 3, 4}, 5},
		{"before middle with final Unidentified", 3, "before", "unidentified", false, 3, []int{1, 2, 4}, 5},
		{"after middle reuses empty final", 2, "after", "empty", false, 2, []int{1, 2, 4}, 0},
		{"empty final pending review needs space", 3, "before", "empty", true, 3, []int{1, 2, 4}, 0},
		{"after final leaves former final Card unchanged", 4, "after", "card", false, 3, []int{1, 2, 3}, 4},
		{"after empty final still needs a Leaf", 4, "after", "empty", false, 3, []int{1, 2, 3}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			api := newTestAPI(t)
			owner := api.newUserToken(t)
			id := newBinderCollection(t, api, owner)
			createBinder(t, api, owner, id, 2, 2, 2)
			cards := newTestCards(t, 4)
			for page := 1; page <= 3; page++ {
				decodeBinderPage(t, placeCardAt(api, owner, id, page, 2, 1, cards[page-1]))
			}
			if tt.last == "card" {
				decodeBinderPage(t, placeCardAt(api, owner, id, 4, 1, 2, cards[3]))
			}
			if tt.last == "unidentified" {
				decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 4, 1, 2))
			}
			versions := make([]string, 4)
			for page := 1; page <= 4; page++ {
				versions[page-1] = getPage(t, api, owner, id, page).Data.Version
			}
			resp := api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{
				"operationId": uuid.NewString(), "expectedLeafCount": 2, "page": tt.page, "placement": tt.placement, "reserveLastPage": tt.reserve,
			})
			require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
			boundary := tt.page
			if tt.placement == "after" {
				boundary++
			}
			assert.NotContains(t, versions, getPage(t, api, owner, id, boundary).Data.Version)
			for oldPage, version := range versions {
				page := oldPage + 1
				if page >= boundary {
					page++
				}
				if page <= tt.leaves*2 {
					assert.Equal(t, version, getPage(t, api, owner, id, page).Data.Version)
				}
			}
			for page := 1; page <= tt.leaves*2; page++ {
				got := getPage(t, api, owner, id, page).Data
				assert.Equal(t, tt.leaves, got.Layout.LeafCount)
				for index, slot := range got.Slots {
					if index == 1 && page == tt.lastPage {
						assert.Equal(t, tt.last, slot.State)
						if tt.last == "card" {
							require.NotNil(t, slot.Card)
							assert.Equal(t, cards[3].String(), slot.Card.ID)
						}
						continue
					}
					cardIndex := -1
					for i, at := range tt.cardPages {
						if page == at && index == 2 {
							cardIndex = i
						}
					}
					if cardIndex >= 0 {
						require.NotNil(t, slot.Card)
						assert.Equal(t, cards[cardIndex].String(), slot.Card.ID)
					} else {
						assert.Equal(t, "empty", slot.State, "Page %d Slot %d", page, index)
					}
				}
			}
		})
	}
}

func TestBinderAddPageRefusalsLeaveSavedContentsUnchanged(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 1)
	card := newTestCards(t, 1)[0]
	decodeBinderPage(t, placeCardAt(api, owner, id, 1, 1, 1, card))
	decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 2, 1, 1))
	before := []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2)}
	for _, tt := range []struct {
		name, token, placement string
		page, status           int
	}{
		{"other owner", other, "before", 1, http.StatusNotFound},
		{"guest", "", "before", 1, http.StatusUnauthorized},
		{"zero Page", owner, "before", 0, http.StatusUnprocessableEntity},
		{"past final Page", owner, "before", 3, http.StatusNotFound},
		{"bad placement", owner, "beside", 1, http.StatusUnprocessableEntity},
	} {
		t.Run(tt.name, func(t *testing.T) {
			resp := api.Post(binderPath(id)+"/pages", bearer(tt.token), map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 1, "page": tt.page, "placement": tt.placement})
			assert.Equal(t, tt.status, resp.Code, resp.Body.String())
			assert.Equal(t, before, []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2)})
		})
	}
	plain := newBinderCollection(t, api, owner)
	resp := api.Post(binderPath(plain)+"/pages", bearer(owner), map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 1, "page": 1, "placement": "before"})
	assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	assert.Equal(t, 1, masterQuantity(t, api, owner, card))
}

func TestBinderAddPageAtLeafLimit(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	id := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, id, 1, 1, 100)
	decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 1, 1, 1))
	resp := api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 100, "page": 1, "placement": "before"})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	assert.Equal(t, "unidentified", getPage(t, api, owner, id, 2).Data.Slots[0].State)
	before := getPage(t, api, owner, id, 2)
	for _, body := range []map[string]any{
		{"operationId": uuid.NewString(), "expectedLeafCount": 100, "page": 200, "placement": "after"},
		{"operationId": uuid.NewString(), "expectedLeafCount": 100, "page": 1, "placement": "before", "reserveLastPage": true},
	} {
		resp = api.Post(binderPath(id)+"/pages", bearer(owner), body)
		assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
		assert.Equal(t, before, getPage(t, api, owner, id, 2))
	}
	decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 200, 1, 1))
	resp = api.Post(binderPath(id)+"/pages", bearer(owner), map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 100, "page": 1, "placement": "before"})
	assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
	assert.Equal(t, "unidentified", getPage(t, api, owner, id, 200).Data.Slots[0].State)
}

func TestBinderAddPageRollsBackSlotsAndNewLeafOnFailure(t *testing.T) {
	for _, tt := range []struct {
		name, table, after string
		failAt             int
	}{
		{"second Page write", "binder_slots", "gorm:update", 2},
		{"receipt write", "binder_page_insertions", "gorm:create", 1},
		{"second Page identity write", "binder_leaves", "gorm:update", 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			api := newTestAPI(t)
			owner := api.newUserToken(t)
			id := newBinderCollection(t, api, owner)
			createBinder(t, api, owner, id, 1, 1, 1)
			card := newTestCards(t, 1)[0]
			decodeBinderPage(t, placeCardAt(api, owner, id, 1, 1, 1, card))
			decodeBinderPage(t, markUnidentifiedAt(api, owner, id, 2, 1, 1))
			before := []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2)}
			writes := 0
			callback := api.db.Callback().Update()
			if tt.table == "binder_page_insertions" {
				callback = api.db.Callback().Create()
			}
			require.NoError(t, callback.After(tt.after).Register("fail-page-insertion", func(tx *gorm.DB) {
				if tx.Statement.Table == tt.table {
					writes++
					if writes == tt.failAt {
						assert.Error(t, tx.AddError(errors.New("insertion write failed")))
					}
				}
			}))
			t.Cleanup(func() { assert.NoError(t, callback.Remove("fail-page-insertion")) })
			body := map[string]any{"operationId": uuid.NewString(), "expectedLeafCount": 1, "page": 1, "placement": "before"}
			resp := api.Post(binderPath(id)+"/pages", bearer(owner), body)
			require.Equal(t, http.StatusInternalServerError, resp.Code, resp.Body.String())
			assert.Equal(t, before, []binderPageEnvelope{getPage(t, api, owner, id, 1), getPage(t, api, owner, id, 2)})
			resp = api.Get(binderPath(id)+"/pages/3", bearer(owner))
			assert.Equal(t, http.StatusNotFound, resp.Code, "the appended Leaf must also roll back")
			rows := listEntryRows(t, api, owner, id)
			quantity, positions := entryRow(t, rows, card)
			assert.Equal(t, 1, quantity)
			assert.Equal(t, []dto.BinderSlotTarget{{Page: 1, Row: 1, Column: 1}}, positions)
			assert.Equal(t, 1, masterQuantity(t, api, owner, card))
			resp = api.Post(binderPath(id)+"/pages", bearer(owner), body)
			require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
			assert.Equal(t, "empty", getPage(t, api, owner, id, 1).Data.Slots[0].State)
			assert.Equal(t, card.String(), getPage(t, api, owner, id, 2).Data.Slots[0].Card.ID)
			assert.Equal(t, "unidentified", getPage(t, api, owner, id, 3).Data.Slots[0].State, "a failed insertion must not leave a receipt")
			assert.Equal(t, 2, getPage(t, api, owner, id, 1).Data.Layout.LeafCount)
			assert.Equal(t, 1, masterQuantity(t, api, owner, card))
		})
	}
}
