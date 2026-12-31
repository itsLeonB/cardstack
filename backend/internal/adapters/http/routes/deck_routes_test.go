package routes

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func deckCards(t *testing.T, api testAPI, names ...string) []uuid.UUID {
	t.Helper()
	ids := newTestCards(t, len(names))
	game := entity.Game{Slug: "pokemon-tcg", Name: "Pokémon TCG"}
	require.NoError(t, api.db.WithContext(t.Context()).Clauses(clause.OnConflict{DoNothing: true}).Create(&game).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Where("slug = ?", "pokemon-tcg").First(&game).Error)
	for i, id := range ids {
		require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", id).Update("name", names[i]).Error)
	}
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id IN ?)", ids).Updates(map[string]any{"published": true, "game_id": game.ID}).Error)
	return ids
}

func TestDecksPersistPersonalBuilds(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Dragapult ex", "Dusknoir", "Budew")
	body := map[string]any{"keyPokemonCardIds": cards}
	resp := api.Post("/decks", bearer(owner), body)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var created struct {
		Data dto.DeckSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &created))
	assert.Equal(t, "Dragapult ex / Dusknoir / Budew", created.Data.DisplayName)
	require.Len(t, created.Data.KeyPokemon, 3)
	path := "/decks/" + created.Data.ID.String()
	resp = api.Get(path, bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var loaded struct {
		Data dto.DeckSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &loaded))
	assert.Equal(t, created.Data, loaded.Data)
	resp = api.Post("/decks", bearer(owner), body)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var duplicate struct {
		Data dto.DeckSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &duplicate))
	assert.NotEqual(t, created.Data.ID, duplicate.Data.ID)
	resp = api.Put(path, bearer(owner), map[string]any{"nameOverride": "My build", "keyPokemonCardIds": []uuid.UUID{cards[2], cards[1], cards[2]}})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	resp = api.Get(path, bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &loaded))
	assert.Equal(t, "My build", loaded.Data.DisplayName)
	assert.Equal(t, "My build", loaded.Data.NameOverride)
	require.Len(t, loaded.Data.KeyPokemon, 2)
	assert.Equal(t, "Budew", loaded.Data.KeyPokemon[0].Name)
	assert.Equal(t, "Dusknoir", loaded.Data.KeyPokemon[1].Name)
	resp = api.Get("/decks", bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var list struct {
		Data []dto.DeckSummary `json:"data"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
	assert.Len(t, list.Data, 2)
	other := api.newUserToken(t)
	require.Equal(t, http.StatusCreated, api.Post("/decks", bearer(other), body).Code)
	for _, tc := range []struct {
		page int
		want []dto.DeckSummary
	}{
		{1, []dto.DeckSummary{duplicate.Data}},
		{2, []dto.DeckSummary{loaded.Data}},
		{3, []dto.DeckSummary{}},
	} {
		resp := api.Get(fmt.Sprintf("/decks?limit=1&page=%d", tc.page), bearer(owner))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var page struct {
			Data []dto.DeckSummary
			Meta dto.PaginationMeta
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &page))
		assert.Equal(t, dto.PaginationMeta{Total: 2, Page: tc.page, Limit: 1}, page.Meta)
		assert.Equal(t, tc.want, page.Data)
	}
}

func TestDeckListBoundsRepeatedBuilds(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Dragapult ex", "Dusknoir", "Budew", "Drakloak")
	resp := api.Post("/decks", bearer(owner), map[string]any{"keyPokemonCardIds": cards})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var original struct{ Data dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &original))

	// Copies share a timestamp and exceed PostgreSQL's 65,535 bind parameters if read together by name.
	const copies = 16384
	require.NoError(t, api.db.WithContext(t.Context()).Exec(`WITH copies AS (
		INSERT INTO decks (profile_id)
		SELECT profile_id FROM decks CROSS JOIN generate_series(1, ?) WHERE id = ? RETURNING id
	)
	INSERT INTO deck_key_pokemon (deck_id, name, position)
	SELECT copies.id, k.name, k.position FROM copies CROSS JOIN deck_key_pokemon k WHERE k.deck_id = ?`,
		copies, original.Data.ID, original.Data.ID).Error)

	var previous string
	for _, page := range []int{1, 2, math.MaxInt/24 + 2} {
		resp := api.Get(fmt.Sprintf("/decks?page=%d", page), bearer(owner))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var list struct {
			Data []dto.DeckSummary
			Meta dto.PaginationMeta
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
		require.Equal(t, dto.PaginationMeta{Total: copies + 1, Page: page, Limit: 24}, list.Meta)
		if page > 2 {
			require.Empty(t, list.Data)
			continue
		}
		require.Len(t, list.Data, 24)
		for _, deck := range list.Data {
			if previous != "" {
				require.Less(t, deck.ID.String(), previous)
			}
			previous = deck.ID.String()
			require.Equal(t, original.Data.KeyPokemon, deck.KeyPokemon)
		}
	}
}

func TestDeckReadsKeepOneSavedVersion(t *testing.T) {
	for _, list := range []bool{false, true} {
		t.Run(fmt.Sprint(list), func(t *testing.T) {
			api := newTestAPI(t)
			owner := api.newUserToken(t)
			cards := deckCards(t, api, "Dragapult ex", "Dusknoir")
			response := api.Post("/decks", bearer(owner), map[string]any{"nameOverride": "Before", "keyPokemonCardIds": cards[:1]})
			require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
			var before struct{ Data dto.DeckSummary }
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &before))
			path := "/decks/" + before.Data.ID.String()
			var edited atomic.Bool
			const callback = "edit-deck-between-parent-and-children"
			require.NoError(t, api.db.Callback().Query().After("gorm:query").Before("gorm:preload").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Table != "decks" {
					return
				}
				switch tx.Statement.Dest.(type) {
				case *entity.Deck, *[]entity.Deck:
				default:
					return
				}
				if !edited.CompareAndSwap(false, true) {
					return
				}
				update := api.Put(path, bearer(owner), map[string]any{"nameOverride": "After", "keyPokemonCardIds": cards[1:]})
				require.Equal(t, http.StatusOK, update.Code, update.Body.String())
			}))
			t.Cleanup(func() { require.NoError(t, api.db.Callback().Query().Remove(callback)) })
			target := path
			if list {
				target = "/decks"
			}
			response = api.Get(target, bearer(owner))
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.True(t, edited.Load())
			var got dto.DeckSummary
			if list {
				var envelope struct{ Data []dto.DeckSummary }
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
				require.Len(t, envelope.Data, 1)
				got = envelope.Data[0]
			} else {
				var envelope struct{ Data dto.DeckSummary }
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
				got = envelope.Data
			}
			assert.Equal(t, before.Data, got)
			response = api.Get(path, bearer(owner))
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var after struct{ Data dto.DeckSummary }
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &after))
			assert.Equal(t, "After", after.Data.NameOverride)
			require.Len(t, after.Data.KeyPokemon, 1)
			assert.Equal(t, "Dusknoir", after.Data.KeyPokemon[0].Name)
		})
	}
}

func TestDeckPokemonGroupsExactPrintedNamesBeforePaging(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	prefix := "Deck-" + uuid.NewString() + " "
	names := []string{prefix + "Dragapult ex", prefix + "Dragapult", prefix + "Dragapult V", prefix + "Alolan Vulpix", prefix + "Vulpix", prefix + "Lillie's Clefairy"}
	cards := deckCards(t, api, names...)
	// A second art in the same set, and a card from a different set, share one identity.
	second := deckCards(t, api, names[0])[0]
	art := api.cardRow(t, cards[0])
	art.ID = uuid.Nil
	art.LocalID = "alternate"
	art.ImageKey = "alternate-art"
	require.NoError(t, api.db.WithContext(t.Context()).Create(&art).Error)
	var got []string
	for page := 1; page <= 3; page++ {
		resp := api.Get("/decks/key-pokemon?search="+prefix[:len(prefix)-1]+"&limit=2&page="+fmt.Sprint(page), bearer(owner))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		var list struct {
			Data []dto.CardSummary
			Meta dto.PaginationMeta
		}
		require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
		assert.Equal(t, 6, list.Meta.Total)
		require.Len(t, list.Data, 2)
		for _, card := range list.Data {
			got = append(got, card.Name)
		}
	}
	assert.ElementsMatch(t, names, got)
	page := math.MaxInt/60 + 2
	oversized := api.Get(fmt.Sprintf("/decks/key-pokemon?search=%s&limit=60&page=%d", prefix[:len(prefix)-1], page), bearer(owner))
	require.Equal(t, http.StatusOK, oversized.Code, oversized.Body.String())
	var empty struct {
		Data []dto.CardSummary
		Meta dto.PaginationMeta
	}
	require.NoError(t, json.Unmarshal(oversized.Body.Bytes(), &empty))
	assert.Equal(t, dto.PaginationMeta{Total: 6, Page: page, Limit: 60}, empty.Meta)
	assert.Empty(t, empty.Data)
	resp := api.Post("/decks", bearer(owner), map[string]any{"keyPokemonCardIds": []uuid.UUID{cards[0], second, art.ID, cards[1]}})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var deck struct{ Data dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deck))
	assert.Equal(t, []string{names[0], names[1]}, []string{deck.Data.KeyPokemon[0].Name, deck.Data.KeyPokemon[1].Name})
	assert.Len(t, deck.Data.KeyPokemon, 2)
}

func TestDecksRejectPrivateAccessAndInvalidSelections(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	prefix := "Private-" + uuid.NewString()
	cards := deckCards(t, api, prefix+" Valid", prefix+" Trainer", prefix+" Energy", prefix+" Valid two")
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", cards[1]).Update("category", "Trainer").Error)
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", cards[2]).Update("category", "Energi").Error)
	wrongGame := newTestCards(t, 1)[0]
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", wrongGame).Update("published", true).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", wrongGame).Update("name", prefix+" Wrong game").Error)
	hidden := deckCards(t, api, prefix+" Hidden")[0]
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", hidden).Update("published", false).Error)
	body := map[string]any{"keyPokemonCardIds": cards[:1]}
	resp := api.Post("/decks", bearer(owner), body)
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var deck struct{ Data dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deck))
	path := "/decks/" + deck.Data.ID.String()
	for _, target := range []string{"/decks", path, "/decks/key-pokemon"} {
		assert.Equal(t, http.StatusUnauthorized, api.Get(target).Code, target)
	}
	assert.Equal(t, http.StatusUnauthorized, api.Post("/decks", body).Code)
	assert.Equal(t, http.StatusUnauthorized, api.Put(path, body).Code)
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(other)).Code)
	assert.Equal(t, http.StatusNotFound, api.Put(path, bearer(other), body).Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/decks/"+uuid.Nil.String(), bearer(owner)).Code)
	resp = api.Get("/decks", bearer(other))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var list struct{ Data []dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
	assert.Empty(t, list.Data)
	cases := []struct {
		name   string
		ids    any
		status int
	}{
		{"unknown", []uuid.UUID{uuid.New()}, http.StatusBadRequest},
		{"zero", []uuid.UUID{uuid.Nil}, http.StatusBadRequest},
		{"unpublished", []uuid.UUID{hidden}, http.StatusBadRequest},
		{"trainer", []uuid.UUID{cards[1]}, http.StatusBadRequest},
		{"energy", []uuid.UUID{cards[2]}, http.StatusBadRequest},
		{"other game", []uuid.UUID{wrongGame}, http.StatusBadRequest},
		{"empty", []uuid.UUID{}, http.StatusUnprocessableEntity},
		{"malformed", []string{"not-a-card-id"}, http.StatusUnprocessableEntity},
		{"mixed valid invalid", []uuid.UUID{cards[0], hidden}, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			invalid := map[string]any{"nameOverride": "Must not save", "keyPokemonCardIds": tc.ids}
			resp := api.Post("/decks", bearer(owner), invalid)
			assert.Equal(t, tc.status, resp.Code, resp.Body.String())
		})
	}
	resp = api.Put(path, bearer(owner), map[string]any{"nameOverride": "Must not save", "keyPokemonCardIds": []uuid.UUID{cards[0], hidden}})
	assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
	resp = api.Get(path, bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var unchanged struct{ Data dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &unchanged))
	assert.Equal(t, deck.Data, unchanged.Data)
	resp = api.Get("/decks", bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &list))
	assert.Len(t, list.Data, 1)
	resp = api.Get("/decks/key-pokemon?search="+prefix, bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	var search struct {
		Data []dto.CardSummary
		Meta dto.PaginationMeta
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &search))
	assert.Equal(t, 2, search.Meta.Total)
	for _, card := range search.Data {
		assert.Equal(t, "Pokémon", card.Category)
		assert.NotEqual(t, hidden, card.ID)
	}
}

func TestDeckEditsNeverChangeInventoryAndClearOverride(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Inventory "+uuid.NewString(), "Unowned "+uuid.NewString())
	collection := newPlainCollection(t, api, owner, 0)
	entryPath := "/collections/" + collection + "/entries"
	resp := api.Post(entryPath, bearer(owner), map[string]any{"cardId": cards[0], "quantity": 7})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	before := api.Get("/inventory/cards", bearer(owner))
	require.Equal(t, http.StatusOK, before.Code, before.Body.String())
	resp = api.Post("/decks", bearer(owner), map[string]any{"nameOverride": "Named", "keyPokemonCardIds": cards})
	require.Equal(t, http.StatusCreated, resp.Code, resp.Body.String())
	var deck struct{ Data dto.DeckSummary }
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deck))
	path := "/decks/" + deck.Data.ID.String()
	resp = api.Put(path, bearer(owner), map[string]any{"nameOverride": "   ", "keyPokemonCardIds": cards[1:]})
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deck))
	assert.Empty(t, deck.Data.NameOverride)
	assert.Equal(t, deck.Data.KeyPokemon[0].Name, deck.Data.DisplayName)
	after := api.Get("/inventory/cards", bearer(owner))
	require.Equal(t, http.StatusOK, after.Code, after.Body.String())
	assert.JSONEq(t, before.Body.String(), after.Body.String())
	// Saved names survive loss of their published representative without leaking that Card.
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.ExpansionSet{}).Where("id IN (SELECT expansion_set_id FROM cards WHERE id = ?)", cards[1]).Update("published", false).Error)
	resp = api.Get(path, bearer(owner))
	require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &deck))
	require.Len(t, deck.Data.KeyPokemon, 1)
	assert.NotEmpty(t, deck.Data.KeyPokemon[0].Name)
	assert.Nil(t, deck.Data.KeyPokemon[0].Card)
}

func TestDeckArchivePreservesEventHistory(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Archive Budew", "Archive Dusknoir")
	deck := createPlayedMatchDeck(t, api, owner, cards[:1], "Recorded build")
	replacement := createPlayedMatchDeck(t, api, owner, cards[1:], "Other build")
	path := "/decks/" + deck.ID.String()
	eventPath := createEventPath(t, api, owner, deck.ID)
	before := eventData[dto.EventSummary](t, api.Get(eventPath, bearer(owner)), http.StatusOK)
	archive := map[string]any{"archived": true}
	assert.Equal(t, http.StatusUnauthorized, api.Put(path+"/archive", archive).Code)
	assert.Equal(t, http.StatusNotFound, api.Put(path+"/archive", bearer(other), archive).Code)
	require.Equal(t, http.StatusNoContent, api.Put(path+"/archive", bearer(owner), archive).Code)
	loaded := eventData[dto.DeckSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	assert.True(t, loaded.Archived)
	assert.Equal(t, deck.ID, loaded.ID)
	assert.Equal(t, deck.KeyPokemon, loaded.KeyPokemon)
	assert.Equal(t, deck.DisplayName, loaded.DisplayName)
	assert.Equal(t, before, eventData[dto.EventSummary](t, api.Get(eventPath, bearer(owner)), http.StatusOK))
	active := eventData[[]dto.DeckSummary](t, api.Get("/decks", bearer(owner)), http.StatusOK)
	require.Len(t, active, 1)
	assert.Equal(t, replacement.ID, active[0].ID)
	all := eventData[[]dto.DeckSummary](t, api.Get("/decks?includeArchived=true", bearer(owner)), http.StatusOK)
	require.Len(t, all, 2)
	assert.Empty(t, eventData[[]dto.DeckSummary](t, api.Get("/decks?includeArchived=true", bearer(other)), http.StatusOK))
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(other)).Code)

	newEvent := map[string]any{"creationKey": uuid.NewString(), "name": "New", "date": "2026-12-02", "deckId": deck.ID}
	assert.Equal(t, http.StatusBadRequest, api.Post("/events", bearer(owner), newEvent).Code)
	edit := map[string]any{"saveKey": uuid.NewString(), "version": 1, "name": "Corrected", "date": "2026-12-03", "deckId": deck.ID}
	assert.Equal(t, http.StatusBadRequest, api.Put(eventPath, bearer(owner), edit).Code)
	delete(edit, "deckId")
	corrected := eventData[dto.EventSummary](t, api.Put(eventPath, bearer(owner), edit), http.StatusOK)
	assert.Equal(t, before.Deck, corrected.Deck)
	round := eventData[dto.RoundSummary](t, api.Post(eventPath+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "notes": "Resumed"}), http.StatusCreated)
	fixed := eventData[dto.RoundSummary](t, api.Put(eventPath+"/rounds/"+round.ID.String(), bearer(owner), map[string]any{"version": 1, "result": "win", "notes": "Finished"}), http.StatusOK)
	assert.Equal(t, "win", fixed.Game.Result)
	assert.Equal(t, before.Deck, eventData[dto.EventSummary](t, api.Get(eventPath, bearer(owner)), http.StatusOK).Deck)

	require.Equal(t, http.StatusNoContent, api.Put(path+"/archive", bearer(owner), map[string]any{"archived": false}).Code)
	loaded = eventData[dto.DeckSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
	assert.False(t, loaded.Archived)
	assert.Equal(t, deck, loaded)
	assert.Len(t, eventData[[]dto.DeckSummary](t, api.Get("/decks", bearer(owner)), http.StatusOK), 2)
	created := eventData[dto.EventSummary](t, api.Post("/events", bearer(owner), newEvent), http.StatusCreated)
	assert.Equal(t, before.Deck, created.Deck)
}

func TestDeckDeletionProtectsPlayAndInventory(t *testing.T) {
	api := newTestAPI(t)
	owner, other := api.newUserToken(t), api.newUserToken(t)
	cards := deckCards(t, api, "Lifecycle Budew")
	collection := newPlainCollection(t, api, owner, 0)
	entriesPath := "/collections/" + collection + "/entries"
	require.Equal(t, http.StatusCreated, api.Post(entriesPath, bearer(owner), map[string]any{"cardId": cards[0], "quantity": 7}).Code)
	unchanged := map[string]string{}
	for _, path := range []string{"/collections", entriesPath, "/inventory/cards"} {
		resp := api.Get(path, bearer(owner))
		require.Equal(t, http.StatusOK, resp.Code, resp.Body.String())
		unchanged[path] = resp.Body.String()
	}
	for _, history := range []string{"unused", "empty Event", "populated Event", "legacy Match"} {
		for _, archived := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/archived=%t", history, archived), func(t *testing.T) {
				deck := createPlayedMatchDeck(t, api, owner, cards, history)
				path := "/decks/" + deck.ID.String()
				var eventPath string
				var event dto.EventSummary
				var legacy dto.PlayedMatchSummary
				switch history {
				case "empty Event", "populated Event":
					eventPath = createEventPath(t, api, owner, deck.ID)
					if history == "populated Event" {
						eventData[dto.RoundSummary](t, api.Post(eventPath+"/rounds", bearer(owner), map[string]any{"creationKey": uuid.NewString(), "result": "win"}), http.StatusCreated)
					}
					event = eventData[dto.EventSummary](t, api.Get(eventPath, bearer(owner)), http.StatusOK)
				case "legacy Match":
					legacy = createPlayedMatch(t, api, owner, map[string]any{"deckId": deck.ID})
				}
				if archived {
					require.Equal(t, http.StatusNoContent, api.Put(path+"/archive", bearer(owner), map[string]any{"archived": true}).Code)
				}
				assert.Equal(t, http.StatusUnauthorized, api.Delete(path).Code)
				assert.Equal(t, http.StatusNotFound, api.Delete(path, bearer(other)).Code)
				if history == "unused" {
					require.Equal(t, http.StatusNoContent, api.Delete(path, bearer(owner)).Code)
					assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(owner)).Code)
					assert.Equal(t, http.StatusNotFound, api.Put(path+"/archive", bearer(owner), map[string]any{"archived": false}).Code)
				} else {
					require.Equal(t, http.StatusConflict, api.Delete(path, bearer(owner)).Code)
					loaded := eventData[dto.DeckSummary](t, api.Get(path, bearer(owner)), http.StatusOK)
					assert.Equal(t, archived, loaded.Archived)
					if eventPath != "" {
						assert.Equal(t, event, eventData[dto.EventSummary](t, api.Get(eventPath, bearer(owner)), http.StatusOK))
					} else {
						assert.Equal(t, legacy, getPlayedMatch(t, api, owner, legacy.ID))
					}
				}
			})
		}
	}
	for path, before := range unchanged {
		after := api.Get(path, bearer(owner))
		require.Equal(t, http.StatusOK, after.Code, after.Body.String())
		assert.JSONEq(t, before, after.Body.String(), path)
	}
}

func TestDeckDeletionWithCompetingReferences(t *testing.T) {
	api := newTestAPI(t)
	owner := api.newUserToken(t)
	cards := deckCards(t, api, "Concurrent lifecycle Budew")
	original := createPlayedMatchDeck(t, api, owner, cards, "Original")
	for _, reference := range []string{"new Event", "replacement Event Deck", "legacy Match"} {
		t.Run(reference, func(t *testing.T) {
			for range 5 {
				deck := createPlayedMatchDeck(t, api, owner, cards, "Competing")
				path := "/decks/" + deck.ID.String()
				writePath := "/events"
				body := map[string]any{"creationKey": uuid.NewString(), "name": "Concurrent", "date": "2026-12-04", "deckId": deck.ID}
				wantWrite := http.StatusCreated
				switch reference {
				case "replacement Event Deck":
					writePath = createEventPath(t, api, owner, original.ID)
					body = map[string]any{"saveKey": uuid.NewString(), "version": 1, "name": "Concurrent", "date": "2026-12-04", "deckId": deck.ID}
					wantWrite = http.StatusOK
				case "legacy Match":
					writePath = "/matches"
					body = map[string]any{"creationKey": uuid.NewString(), "deckId": deck.ID}
				}
				started, written := make(chan struct{}), make(chan int)
				go func() {
					<-started
					if reference == "replacement Event Deck" {
						written <- api.Put(writePath, bearer(owner), body).Code
					} else {
						written <- api.Post(writePath, bearer(owner), body).Code
					}
				}()
				close(started)
				deleted := api.Delete(path, bearer(owner)).Code
				writeStatus := <-written
				if deleted == http.StatusNoContent {
					require.Equal(t, http.StatusNotFound, writeStatus)
					assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(owner)).Code)
				} else {
					require.Equal(t, http.StatusConflict, deleted)
					require.Equal(t, wantWrite, writeStatus)
					assert.Equal(t, http.StatusOK, api.Get(path, bearer(owner)).Code)
				}
			}
		})
	}
}
