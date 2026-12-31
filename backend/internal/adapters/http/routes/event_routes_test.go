package routes

import (
	"encoding/json"
	"fmt"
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
	assert.Equal(t, dto.PlayedGameSummary{ID: first.Game.ID, Number: 1, Version: 2, Notes: "Turn one", FirstPlayer: "opponent"}, saved.Game)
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

func TestEventPlayedGames(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	first := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "result": "win", "notes": "opening"}), http.StatusCreated)
	roundPath := path + "/rounds/" + first.ID.String()
	games := roundPath + "/games"
	add := map[string]any{"creationKey": uuid.NewString(), "version": 1}
	added := eventData[dto.AddPlayedGameResult](t, api.Post(games, bearer(owner), add), http.StatusCreated)
	pair := added.RoundSummary
	assert.Equal(t, "in_progress", pair.Status)
	assert.Empty(t, pair.Result)
	assert.Equal(t, 2, pair.PlayedGameCount)
	assert.Equal(t, added, eventData[dto.AddPlayedGameResult](t, api.Post(games, bearer(owner), add), http.StatusCreated))
	reload := func() dto.EventSummary {
		return eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	}
	assert.Equal(t, []dto.RoundSummary{pair}, reload().Rounds)
	assert.Equal(t, 2, reload().PlayedGameCount)
	require.Len(t, pair.Games, 2)
	assert.Equal(t, pair.Game, pair.Games[0])
	assert.Equal(t, first.Game.ID, pair.Game.ID)
	secondID := pair.Games[1].ID
	assert.Equal(t, secondID, added.AddedGameID)
	assert.NotEqual(t, first.Game.ID, secondID)
	assert.Equal(t, dto.PlayedGameSummary{ID: secondID, Number: 2, Version: 2, FirstPlayer: "unknown"}, pair.Games[1])
	edit := func(version int, id uuid.UUID, result string) *httptest.ResponseRecorder {
		return api.Put(roundPath, bearer(owner), map[string]any{"version": version, "gameId": id, "firstPlayer": "opponent", "notes": "turn two", "result": result, "opponentNameOverride": "Rival"})
	}
	tied := eventData[dto.RoundSummary](t, edit(2, secondID, "loss"), http.StatusOK)
	assert.Equal(t, "in_progress", tied.Status)
	assert.Empty(t, tied.Result)
	assert.Equal(t, "opening", tied.Game.Notes)
	assert.Equal(t, "Rival", tied.OpponentDisplayName)
	assert.Equal(t, dto.PlayedGameSummary{ID: secondID, Number: 2, Version: 3, FirstPlayer: "opponent", Notes: "turn two", Result: "loss"}, tied.Games[1])
	assert.Equal(t, tied, eventData[dto.RoundSummary](t, edit(2, secondID, "loss"), http.StatusOK))
	appendGame := func(v int) *httptest.ResponseRecorder {
		return api.Post(games, bearer(owner), map[string]any{"version": v, "creationKey": uuid.NewString()})
	}
	three := eventData[dto.RoundSummary](t, appendGame(3), http.StatusCreated)
	require.Len(t, three.Games, 3)
	assert.Empty(t, three.Result)
	assert.Equal(t, http.StatusBadRequest, appendGame(4).Code)
	thirdID := three.Games[2].ID
	replay := eventData[dto.AddPlayedGameResult](t, api.Post(games, bearer(owner), add), http.StatusCreated)
	assert.Equal(t, secondID, replay.AddedGameID)
	assert.Equal(t, three, replay.RoundSummary)
	final := eventData[dto.RoundSummary](t, edit(4, thirdID, "loss"), http.StatusOK)
	assert.Equal(t, "finished", final.Status)
	assert.Equal(t, "loss", final.Result)
	fixed := eventData[dto.RoundSummary](t, edit(5, thirdID, "win"), http.StatusOK)
	assert.Equal(t, "win", fixed.Result)
	rejected := edit(6, secondID, "win")
	assert.Equal(t, http.StatusBadRequest, rejected.Code)
	assert.Contains(t, rejected.Body.String(), "delete game 3 first")
	assert.Equal(t, http.StatusBadRequest, edit(6, secondID, "double_loss").Code)
	assert.Equal(t, http.StatusBadRequest, api.Put(roundPath, bearer(owner), map[string]any{"version": 6, "result": "double_loss"}).Code)
	assert.Equal(t, []dto.RoundSummary{fixed}, reload().Rounds)
	remove := func(v int, id uuid.UUID) *httptest.ResponseRecorder {
		return api.Delete(fmt.Sprintf("%s/%s?version=%d", games, id, v), bearer(owner))
	}
	two := eventData[dto.RoundSummary](t, remove(6, secondID), http.StatusOK)
	require.Len(t, two.Games, 2)
	assert.Equal(t, thirdID, two.Games[1].ID)
	assert.Equal(t, 2, two.Games[1].Number)
	assert.Equal(t, "finished", two.Status)
	assert.Equal(t, "win", two.Result)
	assert.Equal(t, http.StatusBadRequest, appendGame(7).Code)
	single := eventData[dto.RoundSummary](t, remove(7, first.Game.ID), http.StatusOK)
	require.Len(t, single.Games, 1)
	assert.Equal(t, single.Game, single.Games[0])
	assert.Equal(t, dto.PlayedGameSummary{ID: thirdID, Version: 8, Number: 1, FirstPlayer: "opponent", Notes: "turn two", Result: "win"}, single.Game)
	assert.Equal(t, http.StatusBadRequest, remove(8, thirdID).Code)
	doubleLoss := eventData[dto.RoundSummary](t, edit(8, thirdID, "double_loss"), http.StatusOK)
	rejected = appendGame(9)
	assert.Equal(t, http.StatusBadRequest, rejected.Code)
	assert.Contains(t, rejected.Body.String(), "Double Loss")
	assert.Equal(t, []dto.RoundSummary{doubleLoss}, reload().Rounds)
	eventData[dto.RoundSummary](t, edit(9, thirdID, "win"), http.StatusOK)
	pair = eventData[dto.RoundSummary](t, appendGame(10), http.StatusCreated)
	assert.Equal(t, http.StatusBadRequest, appendGame(11).Code)
	eventData[dto.RoundSummary](t, edit(11, pair.Games[1].ID, "loss"), http.StatusOK)
	pending := eventData[dto.RoundSummary](t, appendGame(12), http.StatusCreated)
	require.Len(t, pending.Games, 3)
	last := pending.Games[2].ID
	eventData[dto.RoundSummary](t, edit(13, last, "win"), http.StatusOK)
	reopened := eventData[dto.RoundSummary](t, remove(14, last), http.StatusOK)
	assert.Equal(t, "in_progress", reopened.Status)
	assert.Empty(t, reopened.Result)
	assert.Equal(t, []dto.RoundSummary{reopened}, reload().Rounds)
}

func TestEventPlayedGameScopeAndCompetingWrites(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "Original")
	path := createEventPath(t, api, owner, deck.ID)
	another := createEventPath(t, api, owner, deck.ID)
	create := func() dto.RoundSummary {
		return eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString()}), http.StatusCreated)
	}
	first, untouched := create(), create()
	suffix := "/rounds/" + first.ID.String()
	roundPath := path + suffix
	add := map[string]any{"creationKey": uuid.NewString(), "version": 1}
	for _, resp := range []*httptest.ResponseRecorder{api.Post(roundPath+"/games", bearer(other), add), api.Post(another+suffix+"/games", bearer(owner), add)} {
		assert.Equal(t, http.StatusNotFound, resp.Code)
	}
	var pair [2]*httptest.ResponseRecorder
	var group sync.WaitGroup
	start := make(chan struct{})
	for i := range pair {
		group.Go(func() { <-start; pair[i] = api.Post(roundPath+"/games", bearer(owner), add) })
	}
	close(start)
	group.Wait()
	saved := eventData[dto.RoundSummary](t, pair[0], http.StatusCreated)
	require.Len(t, saved.Games, 2)
	assert.Equal(t, saved, eventData[dto.RoundSummary](t, pair[1], http.StatusCreated))
	second := saved.Games[1].ID
	assert.Equal(t, http.StatusBadRequest, api.Post(roundPath+"/games", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "version": 2}).Code)
	for _, tc := range []struct {
		token, url string
		gameID     uuid.UUID
	}{{other, roundPath, second}, {owner, another + suffix, second}, {owner, roundPath, untouched.Game.ID}, {owner, roundPath, uuid.Nil}} {
		assert.Equal(t, http.StatusNotFound, api.Put(tc.url, bearer(tc.token), map[string]any{"gameId": tc.gameID, "version": 2, "result": "loss"}).Code)
		assert.Equal(t, http.StatusNotFound, api.Delete(tc.url+"/games/"+tc.gameID.String()+"?version=2", bearer(tc.token)).Code)
	}
	reload := func() dto.EventSummary {
		return eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	}
	eventData[dto.RoundSummary](t, api.Put(roundPath, bearer(owner), map[string]any{"version": 2, "gameId": first.Game.ID, "result": "win"}), http.StatusOK)
	saved = eventData[dto.RoundSummary](t, api.Put(roundPath, bearer(owner), map[string]any{"version": 3, "gameId": second, "result": "loss"}), http.StatusOK)
	before := reload()
	require.Equal(t, []dto.RoundSummary{saved, untouched}, before.Rounds)
	var responses [3]*httptest.ResponseRecorder
	start = make(chan struct{})
	group.Go(func() {
		<-start
		responses[0] = api.Post(roundPath+"/games", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "version": 4})
	})
	group.Go(func() {
		<-start
		responses[1] = api.Put(roundPath, bearer(owner), map[string]any{"version": 4, "gameId": second, "result": "win"})
	})
	group.Go(func() {
		<-start
		responses[2] = api.Delete(roundPath+"/games/"+first.Game.ID.String()+"?version=4", bearer(owner))
	})
	close(start)
	group.Wait()
	var winners []dto.RoundSummary
	for i, resp := range responses {
		if resp.Code == http.StatusConflict {
			continue
		}
		status := http.StatusOK
		if i == 0 {
			status = http.StatusCreated
		}
		winners = append(winners, eventData[dto.RoundSummary](t, resp, status))
	}
	require.Len(t, winners, 1)
	assert.Equal(t, 5, winners[0].Game.Version)
	after := reload()
	assert.Equal(t, []dto.RoundSummary{winners[0], untouched}, after.Rounds)
	assert.Equal(t, before.Deck, after.Deck)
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
	assert.Equal(t, dto.PlayedGameSummary{ID: round.Game.ID, Number: 1, Version: 2, FirstPlayer: "owner", Notes: "Fixed", Result: "double_loss"}, fixed.Game)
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

func TestEventHistoryFilters(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "Same name")
	second := createPlayedMatchDeck(t, api, owner, cards, "Same name")
	older := createEventPath(t, api, owner, deck.ID)
	newer := createEventPath(t, api, owner, deck.ID)
	empty := createEventPath(t, api, owner, deck.ID)
	different := createEventPath(t, api, owner, second.ID)
	add := func(path, result string) dto.RoundSummary {
		body := map[string]any{"creationKey": uuid.NewString()}
		if result != "" {
			body["result"] = result
		}
		return eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), body), http.StatusCreated)
	}
	first := add(older, "win")
	middle := add(older, "")
	last := add(older, "double_loss")
	add(newer, "loss")
	add(different, "win")
	get := func(path string) dto.EventSummary {
		return eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	}
	old, recent, blank, another := get(older), get(newer), get(empty), get(different)
	list := func(query string) []dto.EventSummary {
		return eventData[[]dto.EventSummary](t, api.Get("/events"+query, bearer(owner)), http.StatusOK)
	}
	assert.Equal(t, []dto.EventSummary{another, blank, recent, old}, list(""))
	assert.Equal(t, []dto.EventSummary{recent, old}, list("?deckId="+deck.ID.String()))
	old.Rounds = []dto.RoundSummary{first, last}
	assert.Equal(t, []dto.EventSummary{recent, old}, list("?deckId="+deck.ID.String()+"&status=finished"))
	assert.Equal(t, []dto.EventSummary{old}, list("?deckId="+deck.ID.String()+"&status=finished&page=2&limit=1"))
	old.Rounds = []dto.RoundSummary{middle}
	assert.Equal(t, []dto.EventSummary{old}, list("?status=in_progress"))
	assert.Empty(t, list("?deckId="+second.ID.String()+"&status=in_progress"))
	assert.Empty(t, list("?deckId="+uuid.NewString()))
	assert.Empty(t, eventData[[]dto.EventSummary](t, api.Get("/events?deckId="+deck.ID.String()+"&status=finished", bearer(other)), http.StatusOK))
	for _, query := range []string{"?deckId=bad", "?status=win"} {
		assert.Equal(t, http.StatusUnprocessableEntity, api.Get("/events"+query, bearer(owner)).Code)
	}
}

func TestEventHistoryCountsIncludeHiddenRounds(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	for _, result := range []string{"win", "loss", "double_loss"} {
		body := map[string]any{"creationKey": uuid.NewString(), "result": result}
		round := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), body), http.StatusCreated)
		if result == "double_loss" {
			continue
		}
		roundPath := path + "/rounds/" + round.ID.String()
		pair := eventData[dto.RoundSummary](t, api.Post(roundPath+"/games", bearer(owner), map[string]any{"version": 1, "creationKey": uuid.NewString()}), http.StatusCreated)
		if result == "loss" {
			require.Len(t, pair.Games, 2)
			lost := eventData[dto.RoundSummary](t, api.Put(roundPath, bearer(owner), map[string]any{"version": 2, "gameId": pair.Games[1].ID, "result": "loss"}), http.StatusOK)
			assert.Equal(t, "loss", lost.Result)
		}
	}
	type counts struct {
		RoundCount      int
		PlayedGameCount int
		Rounds          []struct{ PlayedGameCount int }
	}
	for _, url := range []string{"/events?status=in_progress", "/events?deckId=" + deck.ID.String() + "&status=in_progress"} {
		data := eventData[[]counts](t, api.Get(url, bearer(owner)), http.StatusOK)
		require.Len(t, data, 1)
		assert.Equal(t, 3, data[0].RoundCount)
		assert.Equal(t, 5, data[0].PlayedGameCount)
		require.Len(t, data[0].Rounds, 1)
		assert.Equal(t, 2, data[0].Rounds[0].PlayedGameCount)
	}
	full := eventData[counts](t, api.Get(path, bearer(owner)), http.StatusOK)
	assert.Equal(t, 3, full.RoundCount)
	assert.Equal(t, 5, full.PlayedGameCount)
}

func TestEventRoundDeletionPreservesLaterGames(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	unrelated := createEventPath(t, api, owner, deck.ID)
	rounds := make([]dto.RoundSummary, 0, 4)
	for _, result := range []string{"win", "loss", "double_loss", "win"} {
		rounds = append(rounds, eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "result": result, "notes": result, "firstPlayer": "opponent", "opponentKeyPokemon": []string{"Budew"}}), http.StatusCreated))
	}
	target := path + "/rounds/" + rounds[1].ID.String()
	assert.Equal(t, http.StatusUnauthorized, api.Delete(target).Code)
	assert.Equal(t, http.StatusNotFound, api.Delete(target, bearer(other)).Code)
	assert.Equal(t, http.StatusNotFound, api.Delete(unrelated+"/rounds/"+rounds[1].ID.String(), bearer(owner)).Code)
	assert.Equal(t, http.StatusNotFound, api.Delete(path+"/rounds/"+uuid.Nil.String(), bearer(owner)).Code)
	resp := api.Delete(target, bearer(owner))
	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	assert.Equal(t, http.StatusNotFound, api.Delete(target, bearer(owner)).Code)
	remaining := []dto.RoundSummary{rounds[0], rounds[2], rounds[3]}
	remaining[1].Number, remaining[2].Number = 2, 3
	event := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	assert.Equal(t, remaining, event.Rounds)
	assert.Equal(t, 3, event.RoundCount)
	assert.Equal(t, 3, event.PlayedGameCount)
	next := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString()}), http.StatusCreated)
	assert.Equal(t, 4, next.Number)
	for _, round := range append(remaining, next) {
		resp := api.Delete(path+"/rounds/"+round.ID.String(), bearer(owner))
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	}
	event = eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	assert.Empty(t, event.Rounds)
	assert.Zero(t, event.RoundCount)
	assert.Zero(t, event.PlayedGameCount)
	assert.Empty(t, eventData[[]dto.EventSummary](t, api.Get("/events?deckId="+deck.ID.String(), bearer(owner)), http.StatusOK))
}

func TestEventDeletionPreservesOtherHistoryAndInventory(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "")
	entries := "/collections/" + newPlainCollection(t, api, owner, 0) + "/entries"
	resp := api.Post(entries, bearer(owner), map[string]any{"cardId": cards[0], "quantity": 7})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	inventoryBefore := api.Get("/inventory/cards", bearer(owner)).Body.String()
	deckBefore := api.Get("/decks/"+deck.ID.String(), bearer(owner)).Body.String()
	legacy := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID})
	untouched := createEventPath(t, api, owner, deck.ID)
	untouchedBefore := eventData[dto.EventSummary](t, api.Get(untouched, bearer(owner)), http.StatusOK)
	foreignDeck := createPlayedMatchDeck(t, api, other, cards, "")
	foreign := createEventPath(t, api, other, foreignDeck.ID)
	foreignBefore := eventData[dto.EventSummary](t, api.Get(foreign, bearer(other)), http.StatusOK)
	path := createEventPath(t, api, owner, deck.ID)
	for range 3 {
		eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "result": "win"}), http.StatusCreated)
	}
	assert.Equal(t, http.StatusUnauthorized, api.Delete(path+"?roundCount=3&playedGameCount=3").Code)
	assert.Equal(t, http.StatusNotFound, api.Delete(path+"?roundCount=3&playedGameCount=3", bearer(other)).Code)
	assert.Equal(t, http.StatusNotFound, api.Delete("/events/"+uuid.Nil.String()+"?roundCount=0&playedGameCount=0", bearer(owner)).Code)
	resp = api.Delete(path+"?roundCount=3&playedGameCount=3", bearer(owner))
	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(owner)).Code)
	assert.Equal(t, http.StatusNotFound, api.Delete(path+"?roundCount=3&playedGameCount=3", bearer(owner)).Code)
	assert.Equal(t, []dto.EventSummary{untouchedBefore}, eventData[[]dto.EventSummary](t, api.Get("/events", bearer(owner)), http.StatusOK))
	assert.Equal(t, foreignBefore, eventData[dto.EventSummary](t, api.Get(foreign, bearer(other)), http.StatusOK))
	assert.Equal(t, legacy, getPlayedMatch(t, api, owner, legacy.ID))
	assert.JSONEq(t, inventoryBefore, api.Get("/inventory/cards", bearer(owner)).Body.String())
	assert.JSONEq(t, deckBefore, api.Get("/decks/"+deck.ID.String(), bearer(owner)).Body.String())
	resp = api.Delete(untouched+"?roundCount=0&playedGameCount=0", bearer(owner))
	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	assert.Empty(t, eventData[[]dto.EventSummary](t, api.Get("/events", bearer(owner)), http.StatusOK))
}

func TestEventDeletionRequiresFreshCounts(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	confirmed := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	require.Zero(t, confirmed.RoundCount)
	require.Zero(t, confirmed.PlayedGameCount)
	round := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString()}), http.StatusCreated)
	resp := api.Delete(path+"?roundCount=0&playedGameCount=0", bearer(owner))
	require.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
	assert.Contains(t, resp.Body.String(), "this event changed; review the counts and confirm deletion again")
	current := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	require.Len(t, current.Rounds, 1)
	assert.Equal(t, round, current.Rounds[0])
	assert.Equal(t, 1, current.RoundCount)
	assert.Equal(t, 1, current.PlayedGameCount)
	eventData[dto.RoundSummary](t, api.Post(path+"/rounds/"+round.ID.String()+"/games", bearer(owner), map[string]any{"version": 1, "creationKey": uuid.NewString()}), http.StatusCreated)
	assert.Equal(t, http.StatusConflict, api.Delete(path+"?roundCount=1&playedGameCount=1", bearer(owner)).Code)
	resp = api.Delete(path+"?roundCount=1&playedGameCount=2", bearer(owner))
	require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(owner)).Code)
}

func TestEventDeletionRejectsInvalidCounts(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	for _, query := range []string{"", "?roundCount=0", "?playedGameCount=0", "?roundCount=-1&playedGameCount=0", "?roundCount=0&playedGameCount=-1", "?roundCount=no&playedGameCount=0", "?roundCount=0&playedGameCount=1"} {
		t.Run(query, func(t *testing.T) {
			resp := api.Delete(path+query, bearer(owner))
			if query == "?roundCount=0&playedGameCount=1" {
				assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
			} else {
				assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
			}
			assert.Equal(t, http.StatusOK, api.Get(path, bearer(owner)).Code)
		})
	}
}

func TestEventRoundDeletionWithCompetingWrites(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	original := make([]dto.RoundSummary, 6)
	for i := range original {
		original[i] = eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "notes": "keep"}), http.StatusCreated)
	}
	start := make(chan struct{})
	var group sync.WaitGroup
	var deleted [2]*httptest.ResponseRecorder
	var created [3]*httptest.ResponseRecorder
	var updated *httptest.ResponseRecorder
	for i, index := range []int{1, 3} {
		group.Go(func() { <-start; deleted[i] = api.Delete(path+"/rounds/"+original[index].ID.String(), bearer(owner)) })
	}
	for i := range created {
		group.Go(func() {
			<-start
			created[i] = api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "notes": "new"})
		})
	}
	group.Go(func() {
		<-start
		updated = api.Put(path+"/rounds/"+original[5].ID.String(), bearer(owner), map[string]any{"version": 1, "notes": "updated", "result": "win"})
	})
	close(start)
	group.Wait()
	for _, resp := range deleted {
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	}
	for _, resp := range created {
		eventData[dto.RoundSummary](t, resp, http.StatusCreated)
	}
	saved := eventData[dto.RoundSummary](t, updated, http.StatusOK)
	event := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	require.Len(t, event.Rounds, 7)
	games := make(map[uuid.UUID]dto.PlayedGameSummary)
	for i, round := range event.Rounds {
		assert.Equal(t, i+1, round.Number)
		games[round.ID] = round.Game
	}
	assert.NotContains(t, games, original[1].ID)
	assert.NotContains(t, games, original[3].ID)
	for _, index := range []int{0, 2, 4} {
		assert.Equal(t, original[index].Game, games[original[index].ID])
	}
	assert.Equal(t, saved.Game, games[original[5].ID])
	for _, resp := range created {
		r := eventData[dto.RoundSummary](t, resp, http.StatusCreated)
		assert.Equal(t, r.Game, games[r.ID])
	}
}

func TestEventDeletionWithCompetingWrites(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	deck := createPlayedMatchDeck(t, api, owner, deckCards(t, api, "Budew"), "")
	path := createEventPath(t, api, owner, deck.ID)
	round := eventData[dto.RoundSummary](t, api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString()}), http.StatusCreated)
	start := make(chan struct{})
	var group sync.WaitGroup
	var deleted, created, updated, roundUpdated *httptest.ResponseRecorder
	group.Go(func() { <-start; deleted = api.Delete(path+"?roundCount=1&playedGameCount=1", bearer(owner)) })
	group.Go(func() {
		<-start
		created = api.Post(path+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString()})
	})
	group.Go(func() {
		<-start
		updated = api.Put(path, bearer(owner), map[string]any{"version": 1, "saveKey": uuid.NewString(), "name": "Changed", "date": "2026-12-02"})
	})
	group.Go(func() {
		<-start
		roundUpdated = api.Put(path+"/rounds/"+round.ID.String(), bearer(owner), map[string]any{"version": 1, "result": "win"})
	})
	close(start)
	group.Wait()
	require.Contains(t, []int{http.StatusNoContent, http.StatusConflict}, deleted.Code, deleted.Body.String())
	if deleted.Code == http.StatusConflict {
		require.Equal(t, http.StatusOK, updated.Code, updated.Body.String())
		require.Equal(t, http.StatusOK, roundUpdated.Code, roundUpdated.Body.String())
		added := eventData[dto.RoundSummary](t, created, http.StatusCreated)
		current := eventData[dto.EventSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
		require.Len(t, current.Rounds, 2)
		assert.ElementsMatch(t, []uuid.UUID{round.ID, added.ID}, []uuid.UUID{current.Rounds[0].ID, current.Rounds[1].ID})
		assert.Equal(t, "Changed", current.Name)
		assert.Equal(t, "2026-12-02", current.Date)
		for _, saved := range current.Rounds {
			if saved.ID == round.ID {
				assert.Equal(t, "win", saved.Result)
			}
		}
		resp := api.Delete(fmt.Sprintf("%s?roundCount=%d&playedGameCount=%d", path, current.RoundCount, current.PlayedGameCount), bearer(owner))
		require.Equal(t, http.StatusNoContent, resp.Code, resp.Body.String())
	} else {
		assert.Equal(t, http.StatusNotFound, created.Code, created.Body.String())
		for _, resp := range []*httptest.ResponseRecorder{updated, roundUpdated} {
			assert.Contains(t, []int{http.StatusOK, http.StatusNotFound}, resp.Code, resp.Body.String())
		}
	}
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(owner)).Code)
	assert.Empty(t, eventData[[]dto.EventSummary](t, api.Get("/events", bearer(owner)), http.StatusOK))
}
