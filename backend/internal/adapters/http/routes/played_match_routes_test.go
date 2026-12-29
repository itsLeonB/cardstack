package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPlayedMatchPersistsPrivateGame(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Dragapult ex", "Dusknoir")
	deck := createPlayedMatchDeck(t, api, owner, cards, "My build")
	saved := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "eventName": "League", "notes": "Private notes"})
	assert.Equal(t, time.Now().UTC().Format(time.DateOnly), saved.PlayedDate)
	assert.Equal(t, 1, saved.Version)
	assert.Equal(t, "in_progress", saved.Status)
	assert.Equal(t, "unknown", saved.FirstPlayer)
	assert.Empty(t, saved.Result)
	assert.Equal(t, []string{}, saved.OpponentKeyPokemon)
	assert.Equal(t, dto.PlayedMatchDeck{ID: deck.ID, NameOverride: "My build", DisplayName: "My build", KeyPokemon: []string{"Dragapult ex", "Dusknoir"}}, saved.Deck)
	assert.Equal(t, "League", saved.EventName)
	assert.Equal(t, "Private notes", saved.Notes)
	assert.Equal(t, saved, getPlayedMatch(t, api, owner, saved.ID))
	second := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID})
	assert.NotEqual(t, saved.ID, second.ID)
	assert.Equal(t, "in_progress", second.Status)
}

func TestPlayedMatchCreateRetriesReturnOriginal(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	name := "Historical Pokémon " + uuid.NewString()
	cards := deckCards(t, api, "Budew", name)
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "Saved build")
	body := map[string]any{"creationKey": uuid.NewString(), "deckId": deck.ID, "notes": "Original notes", "opponentKeyPokemon": []string{name}}
	saved := createPlayedMatch(t, api, owner, body)
	assert.Equal(t, saved, createPlayedMatch(t, api, owner, body))
	resp := api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards[:1], "nameOverride": "Later build"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", cards[1]).Update("published", false).Error)
	assert.Equal(t, saved, createPlayedMatch(t, api, owner, body))
	body["deckId"] = uuid.New()
	body["notes"] = "Replay must not overwrite"
	assert.Equal(t, saved, createPlayedMatch(t, api, owner, body))
	assert.Equal(t, saved, getPlayedMatch(t, api, owner, saved.ID))
	resp = api.Get("/matches", bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var list struct {
		Data []dto.PlayedMatchSummary
		Meta dto.PaginationMeta
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
	assert.Equal(t, []dto.PlayedMatchSummary{saved}, list.Data)
	assert.Equal(t, 1, list.Meta.Total)
}

func TestPlayedMatchCreationKeysStayPrivateToOwner(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "Owner build")
	otherDeck := createPlayedMatchDeck(t, api, other, cards, "Other build")
	key := uuid.NewString()
	saved := createPlayedMatch(t, api, owner, map[string]any{"creationKey": key, "deckId": deck.ID, "notes": "Owner private notes"})
	otherSaved := createPlayedMatch(t, api, other, map[string]any{"creationKey": key, "deckId": otherDeck.ID, "notes": "Other private notes"})
	assert.NotEqual(t, saved.ID, otherSaved.ID)
	assert.Equal(t, "Other private notes", otherSaved.Notes)
	assert.Equal(t, otherDeck.ID, otherSaved.Deck.ID)
	for _, tc := range []struct {
		name, token  string
		own, foreign dto.PlayedMatchSummary
	}{
		{"owner", owner, saved, otherSaved},
		{"other", other, otherSaved, saved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.own, getPlayedMatch(t, api, tc.token, tc.own.ID))
			resp := api.Get("/matches/"+tc.foreign.ID.String(), bearer(tc.token))
			assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
			assert.NotContains(t, resp.Body.String(), tc.foreign.Notes)
			resp = api.Get("/matches", bearer(tc.token))
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			var list struct{ Data []dto.PlayedMatchSummary }
			require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
			assert.Equal(t, []dto.PlayedMatchSummary{tc.own}, list.Data)
		})
	}
}

func TestPlayedMatchCreateRejectsInvalidCreationKeys(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "")
	for _, tc := range []struct {
		name string
		key  any
	}{
		{"absent", nil}, {"null", nil}, {"empty", ""}, {"NUL byte", "\x00"}, {"embedded NUL", "before\x00after"}, {"too long", strings.Repeat("x", 101)}, {"number", 1}, {"object", map[string]any{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := map[string]any{"deckId": deck.ID}
			if tc.name != "absent" {
				body["creationKey"] = tc.key
			}
			resp := api.Post("/matches", bearer(owner), body)
			assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
		})
	}
	resp := api.Get("/matches", bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var list struct {
		Data []dto.PlayedMatchSummary
		Meta dto.PaginationMeta
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
	assert.Empty(t, list.Data)
	assert.Zero(t, list.Meta.Total)
	createPlayedMatch(t, api, owner, map[string]any{"creationKey": strings.Repeat("x", 100), "deckId": deck.ID})
}

func TestPlayedMatchConcurrentCreateRetriesSaveOneMatch(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "")
	body := map[string]any{"creationKey": uuid.NewString(), "deckId": deck.ID, "notes": "Retried submission"}
	const requests = 8
	start := make(chan struct{})
	responses := make(chan *httptest.ResponseRecorder, requests)
	for range requests {
		go func() {
			<-start
			responses <- api.Post("/matches", bearer(owner), body)
		}()
	}
	close(start)
	var saved dto.PlayedMatchSummary
	for range requests {
		resp := <-responses
		require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
		var got struct{ Data dto.PlayedMatchSummary }
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &got))
		if saved.ID == uuid.Nil {
			saved = got.Data
		}
		assert.Equal(t, saved, got.Data)
	}
	resp := api.Get("/matches", bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var list struct {
		Data []dto.PlayedMatchSummary
		Meta dto.PaginationMeta
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
	assert.Equal(t, []dto.PlayedMatchSummary{saved}, list.Data)
	assert.Equal(t, 1, list.Meta.Total)
}

func TestPlayedMatchEditsPreserveOrReplaceDeckSnapshot(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Dragapult ex", "Dusknoir", "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards[:2], "Original")
	other := createPlayedMatchDeck(t, api, owner, cards[:2], "Second build")
	m := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "playedDate": "2026-12-01"})
	path := "/matches/" + m.ID.String()
	resp := api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards[2:], "nameOverride": "Edited"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	resp = api.Put(path, bearer(owner), map[string]any{"version": m.Version, "deckId": deck.ID, "playedDate": "2026-12-02", "firstPlayer": "opponent", "opponentKeyPokemon": []string{"Budew", "Budew", "Dusknoir"}, "opponentNameOverride": "Opponent build", "eventName": "Cup", "notes": "Round notes"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	saved := getPlayedMatch(t, api, owner, m.ID)
	assert.Equal(t, "Original", saved.Deck.DisplayName)
	assert.Equal(t, "Original", saved.Deck.NameOverride)
	assert.Equal(t, []string{"Dragapult ex", "Dusknoir"}, saved.Deck.KeyPokemon)
	assert.Equal(t, "2026-12-02", saved.PlayedDate)
	assert.Equal(t, "opponent", saved.FirstPlayer)
	assert.Equal(t, "Opponent build", saved.OpponentDisplayName)
	assert.Equal(t, []string{"Budew", "Dusknoir"}, saved.OpponentKeyPokemon)
	assert.Equal(t, "Round notes", saved.Notes)
	resp = api.Put(path, bearer(owner), map[string]any{"version": saved.Version, "deckId": other.ID, "playedDate": "2026-12-02", "opponentKeyPokemon": []string{"Budew", "Dusknoir"}})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	saved = getPlayedMatch(t, api, owner, m.ID)
	assert.Equal(t, other.ID, saved.Deck.ID)
	assert.Equal(t, "Second build", saved.Deck.DisplayName)
	assert.Equal(t, []string{"Dragapult ex", "Dusknoir"}, saved.Deck.KeyPokemon)
	assert.Equal(t, "Budew / Dusknoir", saved.OpponentDisplayName)
	assert.Empty(t, saved.Notes)
}

func TestPlayedMatchRejectsStaleSaveAndFinish(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "Original build")
	otherDeck := createPlayedMatchDeck(t, api, owner, cards, "Replacement build")
	m := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "notes": "Original notes"})
	path := "/matches/" + m.ID.String()
	for _, tc := range []struct {
		name string
		body map[string]any
	}{
		{"missing", map[string]any{}},
		{"null", map[string]any{"version": nil}},
		{"zero", map[string]any{"version": 0}},
		{"negative", map[string]any{"version": -1}},
		{"fractional", map[string]any{"version": 1.5}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.body["deckId"] = deck.ID
			resp := api.Put(path, bearer(owner), tc.body)
			assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
			delete(tc.body, "deckId")
			tc.body["result"] = "win"
			resp = api.Post(path+"/finish", bearer(owner), tc.body)
			assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
		})
	}
	assert.Equal(t, m, getPlayedMatch(t, api, owner, m.ID))
	resp := api.Put(path, bearer(owner), map[string]any{"version": 1, "deckId": deck.ID, "notes": "Saved in another tab", "eventName": "League"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	saved := getPlayedMatch(t, api, owner, m.ID)
	assert.Equal(t, 2, saved.Version)
	assert.Equal(t, "Saved in another tab", saved.Notes)
	assert.Equal(t, "League", saved.EventName)
	for _, resp := range []*httptest.ResponseRecorder{
		api.Put(path, bearer(owner), map[string]any{"version": 1, "deckId": otherDeck.ID, "notes": "Stale notes"}),
		api.Post(path+"/finish", bearer(owner), map[string]any{"version": 1, "result": "win", "notes": "Stale finish notes"}),
	} {
		assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
		assert.Contains(t, resp.Body.String(), "this match changed in another tab; reload it before saving")
	}
	assert.Equal(t, saved, getPlayedMatch(t, api, owner, m.ID))
	resp = api.Put(path, bearer(owner), map[string]any{"version": 2, "deckId": otherDeck.ID, "notes": "Fresh notes"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	resp = api.Post(path+"/finish", bearer(owner), map[string]any{"version": 3, "result": "win"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	saved = getPlayedMatch(t, api, owner, m.ID)
	assert.Equal(t, 4, saved.Version)
	assert.Equal(t, "finished", saved.Status)
	assert.Equal(t, "Fresh notes", saved.Notes)
	assert.Equal(t, "Replacement build", saved.Deck.DisplayName)
}

func TestPlayedMatchKeepsSavedOpponentNamesAfterUnpublishing(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	name := "Historical Pokémon " + uuid.NewString()
	cards := deckCards(t, api, "Dragapult ex", name)
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "Saved build")
	otherDeck := createPlayedMatchDeck(t, api, other, cards[:1], "Other build")
	m := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "opponentKeyPokemon": []string{name}})
	remove := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "opponentKeyPokemon": []string{name}})
	otherMatch := createPlayedMatch(t, api, other, map[string]any{"deckId": otherDeck.ID})
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", cards[1]).Update("published", false).Error)
	path := "/matches/" + m.ID.String()
	resp := api.Put(path, bearer(owner), map[string]any{"version": m.Version, "deckId": deck.ID, "opponentKeyPokemon": []string{name}, "notes": "Notes after catalog change"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	saved := getPlayedMatch(t, api, owner, m.ID)
	assert.Equal(t, []string{name}, saved.OpponentKeyPokemon)
	assert.Equal(t, name, saved.OpponentDisplayName)
	resp = api.Post(path+"/finish", bearer(owner), map[string]any{"version": saved.Version, "result": "win"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	finished := getPlayedMatch(t, api, owner, m.ID)
	assert.Equal(t, []string{name}, finished.OpponentKeyPokemon)
	assert.Equal(t, "Notes after catalog change", finished.Notes)
	assert.Equal(t, m.Deck, finished.Deck)
	assert.Equal(t, "finished", finished.Status)
	resp = api.Put("/matches/"+remove.ID.String(), bearer(owner), map[string]any{"version": remove.Version, "deckId": deck.ID})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	removed := getPlayedMatch(t, api, owner, remove.ID)
	assert.Empty(t, removed.OpponentKeyPokemon)
	for _, resp := range []*httptest.ResponseRecorder{
		api.Post("/matches", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "deckId": deck.ID, "opponentKeyPokemon": []string{name}}),
		api.Put("/matches/"+remove.ID.String(), bearer(owner), map[string]any{"version": removed.Version, "deckId": deck.ID, "opponentKeyPokemon": []string{name}}),
		api.Put("/matches/"+otherMatch.ID.String(), bearer(other), map[string]any{"version": otherMatch.Version, "deckId": otherDeck.ID, "opponentKeyPokemon": []string{name}}),
	} {
		assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
	}
	assert.Equal(t, removed, getPlayedMatch(t, api, owner, remove.ID))
	assert.Equal(t, otherMatch, getPlayedMatch(t, api, other, otherMatch.ID))
}

func createPlayedMatchDeck(t *testing.T, api testAPI, owner string, cards []uuid.UUID, name string) dto.DeckSummary {
	t.Helper()
	resp := api.Post("/decks", bearer(owner), map[string]any{"keyPokemonCardIds": cards, "nameOverride": name})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var saved struct{ Data dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &saved))
	return saved.Data
}

func createPlayedMatch(t *testing.T, api testAPI, owner string, body map[string]any) dto.PlayedMatchSummary {
	t.Helper()
	if _, ok := body["creationKey"]; !ok {
		body["creationKey"] = uuid.NewString()
	}
	resp := api.Post("/matches", bearer(owner), body)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var saved struct{ Data dto.PlayedMatchSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &saved))
	return saved.Data
}

func getPlayedMatch(t *testing.T, api testAPI, owner string, id uuid.UUID) dto.PlayedMatchSummary {
	t.Helper()
	resp := api.Get("/matches/"+id.String(), bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var saved struct{ Data dto.PlayedMatchSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &saved))
	return saved.Data
}

func TestPlayedMatchesRejectPrivateAccessAndInvalidSelections(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Dragapult ex", "Dusknoir")
	for _, name := range []string{"Private mon", "Trainer mon", "Wrong game mon", "dragapult ex"} {
		cards = append(cards, deckCards(t, api, name)...)
	}
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "")
	otherDeck := createPlayedMatchDeck(t, api, other, cards[:1], "")
	m := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "notes": "Only the owner may see these notes"})
	path := "/matches/" + m.ID.String()
	for _, token := range []string{other, ""} {
		headers := bearer(token)
		if token == "" {
			headers = ""
		}
		want := http.StatusNotFound
		if token == "" {
			want = http.StatusUnauthorized
		}
		for _, resp := range []*httptest.ResponseRecorder{
			api.Get(path, headers),
			api.Put(path, headers, map[string]any{"version": m.Version, "deckId": deck.ID, "notes": "Overwrite"}),
			api.Post(path+"/finish", headers, map[string]any{"version": m.Version, "result": "win", "notes": "Overwrite"}),
		} {
			assert.Equal(t, want, resp.Code, resp.Body.String())
			assert.NotContains(t, resp.Body.String(), "Only the owner")
		}
	}
	assert.Equal(t, http.StatusUnauthorized, api.Get("/matches").Code)
	assert.Equal(t, http.StatusUnauthorized, api.Post("/matches", map[string]any{"creationKey": uuid.NewString(), "deckId": deck.ID}).Code)
	for _, deckID := range []uuid.UUID{otherDeck.ID, uuid.New(), uuid.Nil} {
		resp := api.Post("/matches", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "deckId": deckID})
		assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
		resp = api.Put(path, bearer(owner), map[string]any{"version": m.Version, "deckId": deckID})
		assert.Equal(t, http.StatusNotFound, resp.Code, resp.Body.String())
	}
	for _, id := range []uuid.UUID{uuid.Nil, uuid.New()} {
		assert.Equal(t, http.StatusNotFound, api.Get("/matches/"+id.String(), bearer(owner)).Code)
	}
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", cards[2]).Update("published", false).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", cards[3]).Update("category", "Trainer").Error)
	otherGame := entity.Game{Slug: uuid.NewString(), Name: "Other game"}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&otherGame).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", cards[4]).Update("game_id", otherGame.ID).Error)
	for _, names := range [][]string{{"Not a catalog Pokémon"}, {""}, {"Private mon"}, {"Trainer mon"}, {"Wrong game mon"}, {"Dragapult EX"}} {
		for _, update := range []bool{false, true} {
			body := map[string]any{"creationKey": uuid.NewString(), "deckId": deck.ID, "opponentKeyPokemon": names}
			var resp *httptest.ResponseRecorder
			if update {
				delete(body, "creationKey")
				body["version"] = m.Version
				resp = api.Put(path, bearer(owner), body)
			} else {
				resp = api.Post("/matches", bearer(owner), body)
			}
			assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
			assert.Contains(t, resp.Body.String(), `"code":"match_input_rejected"`)
		}
	}
	for _, body := range []map[string]any{
		{"deckId": deck.ID, "firstPlayer": "random"},
		{"deckId": deck.ID, "playedDate": "2026-02-30"},
		{"deckId": deck.ID, "playedDate": "tomorrow"},
		{},
	} {
		body["creationKey"] = uuid.NewString()
		resp := api.Post("/matches", bearer(owner), body)
		assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
	}
	// Full printed names remain distinct even when only their case differs.
	named := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "opponentKeyPokemon": []string{"Dragapult ex", "dragapult ex"}})
	assert.Equal(t, []string{"Dragapult ex", "dragapult ex"}, named.OpponentKeyPokemon)
	assert.Equal(t, m, getPlayedMatch(t, api, owner, m.ID))
}

func TestPlayedMatchListOrdersPlayedDatesAndScopesOwner(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	other := api.newUserToken(t)
	cards := deckCards(t, api, "Budew")
	deck := createPlayedMatchDeck(t, api, owner, cards, "")
	otherDeck := createPlayedMatchDeck(t, api, other, cards, "")
	newer := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "playedDate": "2026-12-03"})
	older := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "playedDate": "2026-11-01"})
	createPlayedMatch(t, api, other, map[string]any{"deckId": otherDeck.ID, "playedDate": "2026-12-04", "notes": "Other private notes"})
	resp := api.Post("/matches/"+older.ID.String()+"/finish", bearer(owner), map[string]any{"version": older.Version, "result": "win"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	older = getPlayedMatch(t, api, owner, older.ID)
	for _, tc := range []struct {
		path string
		want []dto.PlayedMatchSummary
		page int
	}{
		{"/matches?limit=1", []dto.PlayedMatchSummary{newer}, 1},
		{"/matches?limit=1&page=2", []dto.PlayedMatchSummary{older}, 2},
		{"/matches?limit=1&page=3", []dto.PlayedMatchSummary{}, 3},
	} {
		resp := api.Get(tc.path, bearer(owner))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var list struct {
			Data []dto.PlayedMatchSummary
			Meta dto.PaginationMeta
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
		assert.Equal(t, tc.want, list.Data)
		assert.Equal(t, dto.PaginationMeta{Page: tc.page, Limit: 1, Total: 2}, list.Meta)
	}
}

func TestPlayedMatchFinishRequiresResultAndFreezesHistory(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Dragapult ex")
	deck := createPlayedMatchDeck(t, api, owner, cards, "Saved build")
	finished := []dto.PlayedMatchSummary{}
	for _, result := range []string{"win", "loss", "double_loss"} {
		t.Run(result, func(t *testing.T) {
			m := createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID, "notes": "Existing notes", "firstPlayer": "owner", "opponentKeyPokemon": []string{"Dragapult ex"}})
			path := "/matches/" + m.ID.String()
			for _, body := range []map[string]any{{"version": m.Version}, {"version": m.Version, "result": ""}, {"version": m.Version, "result": "draw"}, {"version": m.Version, "result": "WIN"}} {
				resp := api.Post(path+"/finish", bearer(owner), body)
				assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
			}
			assert.Equal(t, "in_progress", getPlayedMatch(t, api, owner, m.ID).Status)
			finish := map[string]any{"version": m.Version, "result": result}
			switch result {
			case "double_loss":
				finish["notes"] = "Both players lost"
			case "loss":
				finish["notes"] = ""
			}
			resp := api.Post(path+"/finish", bearer(owner), finish)
			require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
			saved := getPlayedMatch(t, api, owner, m.ID)
			assert.Equal(t, "finished", saved.Status)
			assert.Equal(t, result, saved.Result)
			assert.Equal(t, "owner", saved.FirstPlayer)
			assert.Equal(t, []string{"Dragapult ex"}, saved.OpponentKeyPokemon)
			switch result {
			case "double_loss":
				assert.Equal(t, "Both players lost", saved.Notes)
			case "loss":
				assert.Empty(t, saved.Notes)
			default:
				assert.Equal(t, "Existing notes", saved.Notes)
			}
			resp = api.Put(path, bearer(owner), map[string]any{"version": saved.Version, "deckId": deck.ID, "notes": "Changed"})
			assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
			resp = api.Post(path+"/finish", bearer(owner), map[string]any{"version": saved.Version, "result": "loss", "notes": "Changed"})
			assert.Equal(t, http.StatusConflict, resp.Code, resp.Body.String())
			assert.Equal(t, saved, getPlayedMatch(t, api, owner, m.ID))
			finished = append(finished, saved)
		})
	}
	resp := api.Put("/decks/"+deck.ID.String(), bearer(owner), map[string]any{"keyPokemonCardIds": cards, "nameOverride": "Later name"})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	for _, saved := range finished {
		assert.Equal(t, saved, getPlayedMatch(t, api, owner, saved.ID))
	}
}
