package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func eventData[T any](t *testing.T, resp *httptest.ResponseRecorder, status int) T {
	t.Helper()
	require.Equal(t, status, resp.Code, resp.Body.String())
	var response struct{ Data T }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &response))
	return response.Data
}

func TestEventPrivateDeckHistory(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Budew", "Dusknoir")
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "Original")
	second := createPlayedMatchDeck(t, api, owner, cards[:1], "Second")
	legacy := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "eventName": "League"})
	body := map[string]any{"name": " League ", "date": "2026-11-01", "deckId": deck.ID, "creationKey": uuid.NewString()}
	assert.Equal(t, http.StatusNotFound, api.Post("/events", bearer(other), body).Code)
	saved := eventData[dto.EventSummary](t, api.Post("/events", bearer(owner), body), http.StatusCreated)
	require.NotEqual(t, uuid.Nil, saved.ID)
	assert.Equal(t, "League", saved.Name)
	assert.Equal(t, "2026-11-01", saved.Date)
	assert.NotZero(t, saved.CreatedAt)
	assert.Equal(t, []dto.RoundSummary{}, saved.Rounds)
	assert.Equal(t, legacy.Deck, saved.Deck)
	path := "/events/" + saved.ID.String()
	assert.Equal(t, http.StatusUnauthorized, api.Get(path).Code)
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(other)).Code)
	assert.Empty(t, eventData[[]dto.EventSummary](t, api.Get("/events", bearer(other)), http.StatusOK))
	resp := api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards[1:], "nameOverride": "Edited"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	body["deckId"] = second.ID
	assert.Equal(t, saved, eventData[dto.EventSummary](t, api.Post("/events", bearer(owner), body), http.StatusCreated))
	body["creationKey"] = uuid.NewString()
	later := eventData[dto.EventSummary](t, api.Post("/events", bearer(owner), body), http.StatusCreated)
	assert.Equal(t, second.ID, later.Deck.ID)
	body["date"], body["creationKey"] = "2026-10-31", uuid.NewString()
	earlier := eventData[dto.EventSummary](t, api.Post("/events", bearer(owner), body), http.StatusCreated)
	assert.Equal(t, saved, eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK))
	assert.Equal(t, []dto.EventSummary{later, saved, earlier}, eventData[[]dto.EventSummary](t, api.Get("/events", bearer(owner)), http.StatusOK))
	assert.Equal(t, []dto.EventSummary{saved}, eventData[[]dto.EventSummary](t, api.Get("/events?page=2&limit=1", bearer(owner)), http.StatusOK))
	assert.Equal(t, legacy, getPlayedMatch(t, api, owner, legacy.ID))
	for field, value := range map[string]any{"date": "2026-02-30", "deckId": uuid.Nil, "name": "   ", "creationKey": uuid.Nil} {
		invalid := map[string]any{"name": "Casual", "date": "2026-11-01", "deckId": deck.ID, "creationKey": uuid.NewString()}
		invalid[field] = value
		assert.Equal(t, 4, api.Post("/events", bearer(owner), invalid).Code/100, field)
		delete(invalid, field)
		assert.Equal(t, http.StatusUnprocessableEntity, api.Post("/events", bearer(owner), invalid).Code, field)
	}
}

func createEventPath(t *testing.T, api testAPI, owner string, deckID uuid.UUID) string {
	t.Helper()
	e := eventData[dto.EventSummary](t, api.Post("/events", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "name": "Casual", "date": "2026-12-01", "deckId": deckID}), http.StatusCreated)
	return "/events/" + e.ID.String()
}

func TestEventRoundResumeAndFinish(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Budew", "Dusknoir")
	entries := "/collections/" + newPlainCollection(t, api, owner, 0) + "/entries"
	resp := api.Post(entries, bearer(owner), map[string]any{"cardId": cards[0], "quantity": 7})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	inventory := func() string {
		resp := api.Get("/inventory/cards", bearer(owner))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		return resp.Body.String()
	}
	before := inventory()
	deck := createPlayedMatchDeck(t, api, owner, cards, "")
	path := createEventPath(t, api, owner, deck.ID)
	rounds := path + "/rounds"
	body := map[string]any{"creationKey": uuid.NewString()}
	assert.Equal(t, http.StatusNotFound, api.Post(rounds, bearer(other), body).Code)
	for field, value := range map[string]any{"result": "draw", "firstPlayer": "them", "opponentKeyPokemon": []string{"budew"}, "creationKey": uuid.Nil} {
		invalid := map[string]any{"creationKey": uuid.NewString()}
		invalid[field] = value
		assert.Equal(t, 4, api.Post(rounds, bearer(owner), invalid).Code/100, field)
	}
	first := eventData[dto.RoundSummary](t, api.Post(rounds, bearer(owner), body), http.StatusCreated)
	assert.Equal(t, 1, first.Number)
	assert.Equal(t, "in_progress", first.Status)
	assert.Equal(t, "Unknown", first.OpponentDisplayName)
	assert.Equal(t, []string{}, first.OpponentKeyPokemon)
	assert.NotEqual(t, uuid.Nil, first.Game.ID)
	assert.Equal(t, "unknown", first.Game.FirstPlayer)
	assert.Equal(t, 1, first.Game.Version)
	assert.Empty(t, first.Game.Result)
	second := eventData[dto.RoundSummary](t, api.Post(rounds, bearer(owner), map[string]any{"creationKey": uuid.NewString(), "notes": "Later"}), http.StatusCreated)
	assert.NotEqual(t, first.Game.ID, second.Game.ID)
	reload := func() []dto.RoundSummary {
		return eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK).Rounds
	}
	assert.Equal(t, []dto.RoundSummary{first, second}, reload())
	update := map[string]any{"version": 1, "opponentKeyPokemon": []string{"Budew", "Budew", "Dusknoir"}, "firstPlayer": "opponent", "notes": "Turn one"}
	suffix := "/rounds/" + first.ID.String()
	assert.Equal(t, http.StatusNotFound, api.Put(path+suffix, bearer(other), update).Code)
	assert.Equal(t, http.StatusNotFound, api.Put(createEventPath(t, api, owner, deck.ID)+suffix, bearer(owner), update).Code)
	saved := eventData[dto.RoundSummary](t, api.Put(path+suffix, bearer(owner), update), http.StatusOK)
	assert.Equal(t, "Budew / Dusknoir", saved.OpponentDisplayName)
	assert.Equal(t, dto.PlayedGameSummary{ID: first.Game.ID, Version: 2, Notes: "Turn one", FirstPlayer: "opponent"}, saved.Game)
	body["result"] = "loss"
	assert.Equal(t, saved, eventData[dto.RoundSummary](t, api.Post(rounds, bearer(owner), body), http.StatusCreated))
	update["result"], update["opponentNameOverride"] = "double_loss", " Rival build "
	assert.Equal(t, http.StatusConflict, api.Put(path+suffix, bearer(owner), update).Code)
	assert.Equal(t, []dto.RoundSummary{saved, second}, reload())
	update["version"] = 2
	final := eventData[dto.RoundSummary](t, api.Put(path+suffix, bearer(owner), update), http.StatusOK)
	assert.Equal(t, "Rival build", final.OpponentDisplayName)
	assert.Equal(t, "double_loss", final.Game.Result)
	assert.Equal(t, "double_loss", final.Result)
	assert.Equal(t, "finished", final.Status)
	expected := []dto.RoundSummary{final, second}
	for _, result := range []string{"win", "loss"} {
		r := eventData[dto.RoundSummary](t, api.Post(rounds, bearer(owner), map[string]any{"creationKey": uuid.NewString(), "result": result}), http.StatusCreated)
		assert.Equal(t, "finished", r.Status)
		assert.Equal(t, result, r.Game.Result)
		expected = append(expected, r)
	}
	assert.Equal(t, expected, reload())
	assert.JSONEq(t, before, inventory())
}

func TestEventRoundUpdateRetriesReturnStoredRound(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew", "Dusknoir"), "")
	for _, tc := range []struct{ name, result string }{{"in progress", ""}, {"win", "win"}, {"loss", "loss"}, {"double loss", "double_loss"}} {
		t.Run(tc.name, func(t *testing.T) {
			path := createEventPath(t, api, owner, deck.ID)
			round := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString()}), http.StatusCreated)
			updatePath := path + "/rounds/" + round.ID.String()
			body := map[string]any{"version": 1, "opponentKeyPokemon": []string{"Budew", "Dusknoir", "Budew"}, "opponentNameOverride": " Rival build ", "notes": "Turn one"}
			if tc.result != "" {
				body["result"] = tc.result
			}
			saved := eventData[dto.RoundSummary](t, api.Put(updatePath, bearer(owner), body), http.StatusOK)
			require.Equal(t, 2, saved.Game.Version)
			body["opponentNameOverride"], body["firstPlayer"], body["opponentKeyPokemon"] = "Rival build", "unknown", []string{"Budew", "Budew", "Dusknoir", "Budew"}
			for range 2 {
				assert.Equal(t, saved, eventData[dto.RoundSummary](t, api.Put(updatePath, bearer(owner), body), http.StatusOK))
			}
			otherResult := "win"
			if tc.result == "win" {
				otherResult = "loss"
			}
			for field, changed := range map[string]any{"opponentNameOverride": "Other build", "opponentKeyPokemon": []string{"Dusknoir", "Budew"}, "firstPlayer": "owner", "notes": "Turn one ", "result": otherResult} {
				t.Run(field, func(t *testing.T) {
					original, existed := body[field]
					body[field] = changed
					assert.Equal(t, http.StatusConflict, api.Put(updatePath, bearer(owner), body).Code)
					if existed {
						body[field] = original
					} else {
						delete(body, field)
					}
				})
			}
			if tc.result == "" {
				body["version"] = 2
				saved = eventData[dto.RoundSummary](t, api.Put(updatePath, bearer(owner), body), http.StatusOK)
				assert.Equal(t, 3, saved.Game.Version)
				body["version"] = 1
				assert.Equal(t, http.StatusConflict, api.Put(updatePath, bearer(owner), body).Code)
			}
			reloaded := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
			assert.Equal(t, []dto.RoundSummary{saved}, reloaded.Rounds)
		})
	}
}

func TestEventConcurrentRoundNumbersAndRetries(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	const count = 5
	start := make(chan struct{})
	var responses [count][2]*httptest.ResponseRecorder
	var group sync.WaitGroup
	for i := range responses {
		key := uuid.NewString()
		for j := range responses[i] {
			group.Go(func() {
				<-start
				responses[i][j] = api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": key})
			})
		}
	}
	close(start)
	group.Wait()
	event := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	require.Len(t, event.Rounds, count)
	for i, round := range event.Rounds {
		assert.Equal(t, i+1, round.Number)
	}
	created := make([]dto.RoundSummary, 0, count)
	for _, pair := range responses {
		a := eventData[dto.RoundSummary](t, pair[0], http.StatusCreated)
		b := eventData[dto.RoundSummary](t, pair[1], http.StatusCreated)
		assert.Equal(t, a, b)
		created = append(created, a)
	}
	assert.ElementsMatch(t, created, event.Rounds)
	events := eventData[[]dto.EventSummary](t, api.Get("/events", bearer(owner)), http.StatusOK)
	assert.Equal(t, []dto.EventSummary{event}, events)
}

func TestEventCorrections(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Budew", "Dusknoir")
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "Original")
	replacement := createPlayedMatchDeck(t, api, owner, cards[1:], "Replacement")
	foreign := createPlayedMatchDeck(t, api, other, cards[:1], "Foreign")
	untouched := createEventPath(t, api, owner, deck.ID)
	path := createEventPath(t, api, owner, deck.ID)
	round := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "result": "win"}), http.StatusCreated)
	roundPath := path + "/rounds/" + round.ID.String()
	get := func(p string) dto.EventSummary {
		return eventData[dto.EventSummary](t, api.Get(p, bearer(owner)), http.StatusOK)
	}
	before, untouchedBefore := get(path), get(untouched)

	fix := map[string]any{"version": 1, "result": "double_loss", "firstPlayer": "owner", "notes": "Fixed", "opponentNameOverride": "Rival"}
	fixed := eventData[dto.RoundSummary](t, api.Put(roundPath, bearer(owner), fix), http.StatusOK)
	assert.Equal(t, "double_loss", fixed.Result)
	assert.Equal(t, "finished", fixed.Status)
	assert.Equal(t, "Rival", fixed.OpponentDisplayName)
	assert.Equal(t, dto.PlayedGameSummary{ID: round.Game.ID, Version: 2, FirstPlayer: "owner", Notes: "Fixed", Result: "double_loss"}, fixed.Game)
	assert.Equal(t, http.StatusBadRequest, api.Put(roundPath, bearer(owner), map[string]any{"version": 2}).Code)

	resp := api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards[1:], "nameOverride": "Edited"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	edit := map[string]any{"saveKey": uuid.NewString(), "version": 1, "name": " Renamed ", "date": "2026-10-10"}
	assert.Equal(t, http.StatusUnauthorized, api.Put(path, edit).Code)
	assert.Equal(t, http.StatusNotFound, api.Put(path, bearer(other), edit).Code)
	edit["deckId"] = foreign.ID
	assert.Equal(t, http.StatusNotFound, api.Put(path, bearer(owner), edit).Code)
	delete(edit, "deckId")
	assert.Equal(t, before.Deck, get(path).Deck)

	renamed := eventData[dto.EventSummary](t, api.Put(path, bearer(owner), edit), http.StatusOK)
	assert.Equal(t, "Renamed", renamed.Name)
	assert.Equal(t, "2026-10-10", renamed.Date)
	assert.Equal(t, 2, renamed.Version)
	assert.Equal(t, before.Deck, renamed.Deck)
	assert.Equal(t, []dto.RoundSummary{fixed}, renamed.Rounds)

	edit = map[string]any{"saveKey": uuid.NewString(), "version": 2, "name": "Renamed", "date": "2026-10-10", "deckId": replacement.ID}
	swapped := eventData[dto.EventSummary](t, api.Put(path, bearer(owner), edit), http.StatusOK)
	assert.Equal(t, replacement.ID, swapped.Deck.ID)
	assert.Equal(t, []string{"Dusknoir"}, swapped.Deck.KeyPokemon)
	assert.Equal(t, swapped, get(path))
	assert.Equal(t, untouchedBefore, get(untouched))
}

func TestEventSaveKeysKeepRetriesSeparate(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Budew", "Dusknoir")
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "Original")
	path := createEventPath(t, api, owner, deck.ID)
	get := func() dto.EventSummary {
		return eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	}
	original := get()
	keep := map[string]any{"saveKey": uuid.NewString(), "version": 1, "name": original.Name, "date": original.Date}
	kept := eventData[dto.EventSummary](t, api.Put(path, bearer(owner), keep), http.StatusOK)
	assert.Equal(t, original.Deck, kept.Deck)

	resp := api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards[1:], "nameOverride": "Edited"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	correction := map[string]any{"saveKey": uuid.NewString(), "version": 1, "name": original.Name, "date": original.Date, "deckId": deck.ID}
	assert.Equal(t, http.StatusConflict, api.Put(path, bearer(owner), correction).Code)
	assert.Equal(t, kept, get())

	correction["version"] = 2
	corrected := eventData[dto.EventSummary](t, api.Put(path, bearer(owner), correction), http.StatusOK)
	assert.Equal(t, "Edited", corrected.Deck.DisplayName)
	assert.Equal(t, []string{"Dusknoir"}, corrected.Deck.KeyPokemon)
	resp = api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards[:1], "nameOverride": "Later"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	assert.Equal(t, corrected, eventData[dto.EventSummary](t, api.Put(path, bearer(owner), correction), http.StatusOK))
	assert.Equal(t, corrected, get())
}
