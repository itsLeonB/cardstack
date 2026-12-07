package routes

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func mergePair(t *testing.T, api testAPI, c adminCatalog) (entity.Card, entity.Card) {
	t.Helper()
	_, first := createCard(t, api, c, c.cardBody("DAR", "Asia energy", "Energi"))
	_, second := createCard(t, api, c, c.cardBody("100", "Collector energy", "Energi"))
	require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", first.Data.ID).Updates(map[string]any{"created_by": entity.SourcePokemonAsia, "updated_by": entity.SourcePokemonAsia}).Error)
	require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", second.Data.ID).Updates(map[string]any{"created_by": entity.SourceTCGCollector, "updated_by": entity.SourceTCGCollector}).Error)
	return api.cardRow(t, first.Data.ID), api.cardRow(t, second.Data.ID)
}

func TestCardMerge_PreservesFeedbackAndPrivatePhotoAssociations(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	owner, profile := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, owner)
	key := profile + "/" + uuid.NewString() + ".jpg"
	expectJPEG(api, key)
	row := withCard(cardScanRow(collection, "switched"), b.ID, 1, "top")
	row["imageKey"] = key
	row["detection"] = map[string]any{"confident": false, "empty": false, "candidates": []any{map[string]any{"card": map[string]any{"id": strings.ToUpper(b.ID.String())}, "score": 0.8}}}
	response := api.Post("/scan/feedback", bearer(owner), feedbackBatch(row))
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	var before entity.ScanFeedback
	require.NoError(t, api.db.First(&before, "card_id = ?", b.ID).Error)
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	require.Empty(t, preview.BlockedReasons)
	assert.Equal(t, int64(1), preview.ReferenceCounts["scan_feedback"])
	assert.NotContains(t, string(mustJSON(t, preview)), profile)
	assert.NotContains(t, string(mustJSON(t, preview)), key)
	response = api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var after entity.ScanFeedback
	require.NoError(t, api.db.First(&after, "id = ?", before.ID).Error)
	assert.Equal(t, &a.ID, after.CardID)
	assert.NotContains(t, strings.ToLower(string(after.Detection)), b.ID.String())
	assert.Contains(t, string(after.Detection), a.ID.String())
	before.CardID, before.Detection = after.CardID, after.Detection
	assert.Equal(t, before, after, "owner, Collection, photo, scores and review fields stay unchanged")
}

func TestCardMerge_CombinesHoldingsAndPreservesSlots(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	owner, profile := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, owner)
	require.NoError(t, api.db.Model(&entity.Collection{}).Where("id = ?", collection).Update("max_card_count", 5).Error)
	base := "/collections/" + collection + "/entries"
	for i, card := range []entity.Card{a, b} {
		response := api.Post(base, bearer(owner), map[string]any{"cardId": card.ID, "quantity": 3 - i})
		require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
		response = api.Put("/wishlist/items/"+card.ID.String(), bearer(owner), map[string]any{"quantity": 3 - i})
		require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	}
	binder := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, binder, 2, 2, 1)
	decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, 1, a.ID))
	decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 2, 2, b.ID))
	decodeBinderPage(t, placeCardAt(api, owner, binder, 2, 1, 2, b.ID))
	beforeFront, beforeBack := getPage(t, api, owner, binder, 1), getPage(t, api, owner, binder, 2)
	// Slot counts remain authoritative even if old inventory totals drifted.
	require.NoError(t, api.db.Model(&entity.InventoryEntry{}).Where("collection_id = ?", binder).Update("quantity", 99).Error)
	otherOwner := api.newUserToken(t)
	otherCollection := feedbackCollection(t, api, otherOwner)
	response := api.Post("/collections/"+otherCollection+"/entries", bearer(otherOwner), map[string]any{"cardId": b.ID, "quantity": 4})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	response = api.Put("/wishlist/items/"+b.ID.String(), bearer(otherOwner), map[string]any{"quantity": 7})
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	require.Empty(t, preview.BlockedReasons)
	assert.EqualValues(t, 5, preview.ReferenceCounts["inventory_entries"])
	assert.EqualValues(t, 3, preview.ReferenceCounts["binder_slots"])
	assert.EqualValues(t, 3, preview.ReferenceCounts["wishlist_items"])
	for _, private := range []string{profile, collection, binder} {
		assert.NotContains(t, string(mustJSON(t, preview)), private)
	}
	response = api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, 8, masterQuantity(t, api, owner, a.ID))
	assert.Equal(t, 4, masterQuantity(t, api, otherOwner, a.ID))
	otherItems, otherTotal := api.wishlist(t, otherOwner, "")
	require.Equal(t, 1, otherTotal)
	require.Len(t, otherItems, 1)
	assert.Equal(t, a.ID.String(), otherItems[0].Card.ID)
	assert.Equal(t, 7, otherItems[0].WantedQuantity)
	items, total := api.wishlist(t, owner, "")
	require.Equal(t, 1, total)
	require.Len(t, items, 1)
	assert.Equal(t, a.ID.String(), items[0].Card.ID)
	assert.Equal(t, 5, items[0].WantedQuantity)
	assert.Equal(t, 8, items[0].OwnedQuantity)
	front, back := getPage(t, api, owner, binder, 1), getPage(t, api, owner, binder, 2)
	for _, pair := range [][2]binderPageEnvelope{{beforeFront, front}, {beforeBack, back}} {
		for i, slot := range pair[0].Data.Slots {
			assert.Equal(t, slot.Row, pair[1].Data.Slots[i].Row)
			assert.Equal(t, slot.Column, pair[1].Data.Slots[i].Column)
			if slot.Card != nil {
				assert.Equal(t, a.ID.String(), pair[1].Data.Slots[i].Card.ID)
			}
		}
	}
	assert.Equal(t, 3, front.Data.CardTotal)
	assert.Equal(t, 3, back.Data.CardTotal)
	assert.Equal(t, http.StatusNotFound, api.Get(base, c.bearerHeader).Code)
	response = api.Put(base+"/"+a.ID.String(), bearer(owner), map[string]any{"quantity": 6})
	assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
	response = api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, 8, masterQuantity(t, api, owner, a.ID))
}

func TestCardMerge_OverflowAbortsAllHoldingsChanges(t *testing.T) {
	api := catalogTestAPI(t)
	for _, kind := range []string{"inventory", "wishlist"} {
		t.Run(kind, func(t *testing.T) {
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			owner, profile := feedbackCaller(t, api)
			collection := feedbackCollection(t, api, owner)
			binder := newBinderCollection(t, api, owner)
			createBinder(t, api, owner, binder, 1, 1, 1)
			decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, 1, b.ID))
			for i, card := range []entity.Card{a, b} {
				quantity := 1
				if i == 0 {
					quantity = 2147483647
				}
				inventory, wanted := 1, 1
				if kind == "inventory" {
					inventory = quantity
				} else {
					wanted = quantity
				}
				require.NoError(t, api.db.Create(&entity.InventoryEntry{CollectionID: uuid.MustParse(collection), CardID: card.ID, Quantity: inventory}).Error)
				require.NoError(t, api.db.Create(&entity.WishlistItem{ProfileID: uuid.MustParse(profile), CardID: card.ID, WantedQuantity: wanted}).Error)
			}
			page := getPage(t, api, owner, binder, 1)
			items, total := api.wishlist(t, owner, "")
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			preview := previewMerge(t, api, c, body)
			require.Empty(t, preview.BlockedReasons)
			response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
			require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
			assert.Equal(t, a, api.cardRow(t, a.ID))
			assert.Equal(t, b, api.cardRow(t, b.ID))
			assert.Equal(t, page, getPage(t, api, owner, binder, 1))
			after, afterTotal := api.wishlist(t, owner, "")
			assert.Equal(t, total, afterTotal)
			assert.Equal(t, items, after)
			assert.Equal(t, 2, masterQuantity(t, api, owner, b.ID))
			if kind == "inventory" {
				assert.Equal(t, 2147483647, masterQuantity(t, api, owner, a.ID))
			} else {
				assert.Equal(t, 1, masterQuantity(t, api, owner, a.ID))
			}
		})
	}
}

func TestCardMerge_CompletesTheSavedSameCardReview(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "DAR", AcceptedNumber: "DAR", AcceptedExpansionSetID: &c.set.ID, CardID: &a.ID}
	require.NoError(t, api.db.Create(&record).Error)
	evidence := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	resolved := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": evidence.ReviewVersion, "decision": "same", "cardId": b.ID})
	require.Equal(t, http.StatusOK, resolved.Code, resolved.Body.String())
	held := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	require.Equal(t, "card-merge-required", held.Reason)
	require.Equal(t, "review", held.Work)
	require.NotEmpty(t, held.DecisionHistory)

	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	require.Empty(t, preview.BlockedReasons)
	merged := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, merged.Code, merged.Body.String())
	after := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	assert.Empty(t, after.Reason)
	assert.NotEqual(t, "review", after.Work)
	assert.Equal(t, "same", after.Decision)
	require.NotNil(t, after.CardID)
	require.NotNil(t, after.DecisionCardID)
	assert.Equal(t, a.ID, *after.CardID)
	assert.Equal(t, a.ID, *after.DecisionCardID)
	assert.Equal(t, held.DecisionHistory, after.DecisionHistory)
}

func TestCardMerge_PrefersValidatedAsiaImageAndShowsItsProof(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	for _, item := range []struct {
		card                 entity.Card
		source, key, version string
	}{{a, entity.SourceTCGCollector, "cards/collector/immutable", "collector-image"}, {b, entity.SourcePokemonAsia, "cards/asia/immutable", "asia-image"}} {
		require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", item.card.ID).Updates(map[string]any{"image_key": item.key, "image_version": item.version}).Error)
		record := entity.CardSourceRecord{Source: item.source, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: item.card.LocalID, AcceptedNumber: item.card.LocalID, AcceptedExpansionSetID: &c.set.ID, CardID: &item.card.ID, ImageState: "hosted", ValidatedImageVersion: item.version, HostedImageVersion: item.version, HostedImageKey: item.key}
		require.NoError(t, api.db.Create(&record).Error)
	}
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	require.Empty(t, preview.BlockedReasons)
	require.Len(t, preview.Sources, 2)
	for _, source := range preview.Sources {
		assert.True(t, source.Selected)
	}
	require.NotNil(t, preview.ProposedOutcome)
	assert.Equal(t, "asia-image", preview.ProposedOutcome.ImageVersion)
	response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	merged := api.cardRow(t, a.ID)
	assert.Equal(t, "cards/asia/immutable", merged.ImageKey)
	assert.Equal(t, "asia-image", merged.ImageVersion)
	assert.Equal(t, entity.SourcePokemonAsia, merged.CreatedBy)
}

func TestCardMerge_PreviewConfirmKeepsSourcesAndIsIdempotent(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	for _, item := range []struct {
		card           entity.Card
		source, number string
	}{{a, entity.SourcePokemonAsia, "DAR"}, {b, entity.SourceTCGCollector, "100/100"}} {
		record := entity.CardSourceRecord{Source: item.source, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: item.number, AcceptedNumber: item.number, CardID: &item.card.ID, AcceptedExpansionSetID: &c.set.ID}
		require.NoError(t, api.db.Create(&record).Error)
	}
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := api.Post("/admin/cards/merge/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	var out struct {
		Data struct {
			PreviewToken   string    `json:"preview_token"`
			SurvivorID     uuid.UUID `json:"survivor_id"`
			BlockedReasons []string  `json:"blocked_reasons"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(preview.Body.Bytes(), &out))
	require.Empty(t, out.Data.BlockedReasons)
	assert.Equal(t, a.ID, out.Data.SurvivorID)
	require.NotEmpty(t, out.Data.PreviewToken)
	body["preview_token"] = out.Data.PreviewToken
	body["same_print_confirmed"] = true
	confirmed := api.Post("/admin/cards/merge/confirm", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, confirmed.Code, confirmed.Body.String())
	repeated := api.Post("/admin/cards/merge/confirm", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, repeated.Code, repeated.Body.String())
	assert.JSONEq(t, confirmed.Body.String(), repeated.Body.String())
	sources := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, sources, 2)
	for _, source := range sources {
		require.NotNil(t, source.CardID)
		assert.Equal(t, a.ID, *source.CardID)
	}
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/cards?expansionSetId="+c.set.ID.String()+"&localId=100", c.bearerHeader).Code)
}

func previewMerge(t *testing.T, api testAPI, c adminCatalog, body map[string]any) dto.CardMergePreview {
	t.Helper()
	response := api.Post("/admin/cards/merge/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var out struct {
		Data dto.CardMergePreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	return out.Data
}

func TestCardMerge_IdentityImageAndChoiceGuards(t *testing.T) {
	api := catalogTestAPI(t)
	for _, kind := range []string{"Game", "print edition", "Expansion Set", "survivor upload", "retired upload", "survivor hosting", "retired hosting", "wrong survivor", "source identity"} {
		t.Run(kind, func(t *testing.T) {
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			want := ""
			switch kind {
			case "Game", "print edition", "Expansion Set":
				other := c.set
				other.ID = uuid.Nil
				other.Code = uuid.NewString()
				if kind == "Game" {
					another := api.seedAdminCatalog(t)
					other.GameID = another.set.GameID
				}
				if kind == "print edition" {
					another := api.seedAdminCatalog(t)
					other.LocaleID = another.set.LocaleID
				}
				require.NoError(t, api.db.Create(&other).Error)
				require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", b.ID).Update("expansion_set_id", other.ID).Error)
				want = "Cards belong to different " + kind + "s"
			case "survivor upload", "retired upload", "survivor hosting", "retired hosting":
				id := a.ID
				if strings.HasPrefix(kind, "retired") {
					id = b.ID
				}
				update := map[string]any{"image_upload_pending": true}
				if strings.HasSuffix(kind, "hosting") {
					update = map[string]any{"pending_image_version": "in-flight-image"}
				}
				require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", id).Updates(update).Error)
				want = "Card image work is unfinished"
			case "wrong survivor":
				body["survivor_id"] = b.ID
				want = "The unique Asia-created Card must survive"
			case "source identity":
				record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "changed", AcceptedNumber: "DAR", AcceptedExpansionSetID: &c.set.ID, CardID: &a.ID}
				require.NoError(t, api.db.Create(&record).Error)
				want = "Linked source identity needs review"
			}
			preview := previewMerge(t, api, c, body)
			assert.Contains(t, preview.BlockedReasons, want)
			beforeA, beforeB := api.cardRow(t, a.ID), api.cardRow(t, b.ID)
			response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
			require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			assert.Equal(t, beforeA, api.cardRow(t, a.ID))
			assert.Equal(t, beforeB, api.cardRow(t, b.ID))
		})
	}
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	confirmation := mergeConfirmation(body, preview)
	confirmation["same_print_confirmed"] = false
	assert.Equal(t, http.StatusUnprocessableEntity, api.Post("/admin/cards/merge/confirm", c.bearerHeader, confirmation).Code)
	for _, id := range []uuid.UUID{a.ID, uuid.Nil, uuid.New()} {
		response := api.Post("/admin/cards/merge/preview", c.bearerHeader, map[string]any{"card_a_id": a.ID, "card_b_id": id})
		if id != a.ID && id != uuid.Nil {
			assert.Equal(t, http.StatusNotFound, response.Code)
		} else {
			assert.Equal(t, http.StatusUnprocessableEntity, response.Code)
		}
	}
	confirmation = mergeConfirmation(body, preview)
	confirmation["card_a_id"] = b.ID
	confirmation["card_b_id"] = a.ID
	assert.Equal(t, http.StatusConflict, api.Post("/admin/cards/merge/confirm", c.bearerHeader, confirmation).Code)
	confirmation = mergeConfirmation(body, preview)
	confirmation["preview_token"] = uuid.New()
	assert.Equal(t, http.StatusConflict, api.Post("/admin/cards/merge/confirm", c.bearerHeader, confirmation).Code)
}

func TestCardMerge_StaleMetadataOwnershipImageAndSourceEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	for _, change := range []string{"metadata", "creator", "image", "source number", "source ownership", "candidate evidence", "new source"} {
		t.Run(change, func(t *testing.T) {
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "DAR", AcceptedNumber: "DAR", AcceptedExpansionSetID: &c.set.ID, CardID: &a.ID}
			require.NoError(t, api.db.Create(&record).Error)
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			preview := previewMerge(t, api, c, body)
			require.Empty(t, preview.BlockedReasons)
			switch change {
			case "metadata":
				require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", b.ID).Updates(map[string]any{"name": "new Admin name", "updated_by": entity.SourceAdmin}).Error)
			case "creator":
				require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", b.ID).Update("created_by", entity.SourcePokemonAsia).Error)
			case "image":
				require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", b.ID).Update("image_version", "new version").Error)
			case "source number":
				require.NoError(t, api.db.Model(&record).Update("number", "new number").Error)
			case "source ownership":
				require.NoError(t, api.db.Model(&record).Update("card_id", b.ID).Error)
			case "candidate evidence":
				require.NoError(t, api.db.Model(&record).Update("candidates", `[{"cardId":"`+b.ID.String()+`","name":"new evidence"}]`).Error)
			case "new source":
				record.ID = uuid.Nil
				record.UpstreamID = uuid.NewString()
				require.NoError(t, api.db.Create(&record).Error)
			}
			beforeA, beforeB := api.cardRow(t, a.ID), api.cardRow(t, b.ID)
			response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
			require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), "stale")
			assert.Equal(t, beforeA, api.cardRow(t, a.ID))
			assert.Equal(t, beforeB, api.cardRow(t, b.ID))
		})
	}
}

func mergeConfirmation(body map[string]any, preview dto.CardMergePreview) map[string]any {
	out := maps.Clone(body)
	out["preview_token"], out["same_print_confirmed"] = preview.PreviewToken, true
	return out
}

func TestCardMerge_ConcurrentConfirmationsAreIdempotentAndConflictsAreSafe(t *testing.T) {
	api := catalogTestAPI(t)
	for _, sameToken := range []bool{true, false} {
		t.Run(fmt.Sprintf("same token %v", sameToken), func(t *testing.T) {
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			first := previewMerge(t, api, c, body)
			second := first
			if !sameToken {
				second = previewMerge(t, api, c, body)
			}
			responses := make(chan *httptest.ResponseRecorder, 2)
			var workers sync.WaitGroup
			start := make(chan struct{})
			for _, preview := range []dto.CardMergePreview{first, second} {
				workers.Go(func() {
					<-start
					responses <- api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
				})
			}
			close(start)
			workers.Wait()
			close(responses)
			codes := []int{}
			bodies := []string{}
			for response := range responses {
				codes = append(codes, response.Code)
				bodies = append(bodies, response.Body.String())
			}
			if sameToken {
				assert.Equal(t, []int{http.StatusOK, http.StatusOK}, codes)
				assert.JSONEq(t, bodies[0], bodies[1])
			} else {
				assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, codes, bodies)
			}
			var count int64
			require.NoError(t, api.db.Model(&entity.CardMergeRepair{}).Where("card_a_id = ? AND card_b_id = ? AND completed_at IS NOT NULL", a.ID, b.ID).Count(&count).Error)
			assert.EqualValues(t, 1, count)
			assert.Equal(t, a.ID, api.cardRow(t, a.ID).ID)
		})
	}
}

func TestCardMerge_RollsBackAllChangesWhenRepairHistoryFails(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	source := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "100", AcceptedNumber: "100", AcceptedExpansionSetID: &c.set.ID, CardID: &b.ID}
	require.NoError(t, api.db.Create(&source).Error)
	owner, profile := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, owner)
	binder := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, binder, 1, 2, 1)
	for i, card := range []entity.Card{a, b} {
		require.NoError(t, api.db.Create(&entity.InventoryEntry{CollectionID: uuid.MustParse(collection), CardID: card.ID, Quantity: i + 1}).Error)
		require.NoError(t, api.db.Create(&entity.WishlistItem{ProfileID: uuid.MustParse(profile), CardID: card.ID, WantedQuantity: i + 1}).Error)
		decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, i+1, card.ID))
	}
	page := getPage(t, api, owner, binder, 1)
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	require.NoError(t, api.db.Exec("ALTER TABLE card_merge_repairs ADD CONSTRAINT test_merge_history_failure CHECK (completed_at IS NULL)").Error)
	t.Cleanup(func() {
		require.NoError(t, api.db.Exec("ALTER TABLE card_merge_repairs DROP CONSTRAINT IF EXISTS test_merge_history_failure").Error)
	})
	response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	assert.Equal(t, a, api.cardRow(t, a.ID))
	assert.Equal(t, b, api.cardRow(t, b.ID))
	evidence := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, evidence, 1)
	assert.Equal(t, &b.ID, evidence[0].CardID)
	var repair entity.CardMergeRepair
	require.NoError(t, api.db.First(&repair, "id = ?", preview.PreviewToken).Error)
	assert.Nil(t, repair.CompletedAt)
	assert.Empty(t, repair.After)
	assert.Equal(t, page, getPage(t, api, owner, binder, 1))
	assert.Equal(t, 2, masterQuantity(t, api, owner, a.ID))
	assert.Equal(t, 3, masterQuantity(t, api, owner, b.ID))
	items, total := api.wishlist(t, owner, "")
	require.Equal(t, 2, total)
	wanted := map[string]int{}
	for _, item := range items {
		wanted[item.Card.ID] = item.WantedQuantity
	}
	assert.Equal(t, map[string]int{a.ID.String(): 1, b.ID.String(): 2}, wanted)
	require.NoError(t, api.db.Exec("ALTER TABLE card_merge_repairs DROP CONSTRAINT test_merge_history_failure").Error)
	retry := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	assert.Equal(t, http.StatusOK, retry.Code, retry.Body.String())
}

func TestCardMerge_ConcurrentReferenceWritersCannotPassTheCheck(t *testing.T) {
	api := catalogTestAPI(t)
	owner, profile := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, owner)
	for _, kind := range []string{"inventory_entries", "binder_slots", "wishlist_items", "scan_feedback", "embedding_batches"} {
		t.Run(kind, func(t *testing.T) {
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			require.NoError(t, api.db.Create(&entity.InventoryEntry{CollectionID: uuid.MustParse(collection), CardID: b.ID, Quantity: 2}).Error)
			require.NoError(t, api.db.Create(&entity.WishlistItem{ProfileID: uuid.MustParse(profile), CardID: b.ID, WantedQuantity: 2}).Error)
			binder := newBinderCollection(t, api, owner)
			createBinder(t, api, owner, binder, 1, 1, 1)
			placeSlot(t, api, binder, 1, 1, 1, &b.ID, false)
			preview := previewMerge(t, api, c, body)
			tx := api.db.Begin()
			require.NoError(t, tx.Error)
			closed := false
			t.Cleanup(func() {
				if !closed {
					assert.NoError(t, tx.Rollback().Error)
				}
			})
			switch kind {
			case "inventory_entries":
				require.NoError(t, tx.Model(&entity.InventoryEntry{}).Where("collection_id = ? AND card_id = ?", collection, b.ID).Update("quantity", 3).Error)
			case "binder_slots":
				require.NoError(t, tx.Model(&entity.BinderSlot{}).Where("collection_id = ? AND card_id = ?", binder, b.ID).Update("card_id", a.ID).Error)
			case "wishlist_items":
				require.NoError(t, tx.Model(&entity.WishlistItem{}).Where("profile_id = ? AND card_id = ?", profile, b.ID).Update("wanted_quantity", 3).Error)
			case "scan_feedback":
				require.NoError(t, tx.Exec(`INSERT INTO scan_feedback (profile_id,collection_id,source,kind,detection) VALUES (?,?, 'card_scan','unidentified',?::jsonb)`, profile, collection, `{"candidates":[{"card":{"id":"`+b.ID.String()+`"}}]}`).Error)
			case "embedding_batches":
				require.NoError(t, tx.Create(&entity.EmbeddingBatch{JobName: "merge-race-" + uuid.NewString(), Model: api.model, Source: "catalog", State: "uncertain", Manifest: map[string]entity.EmbeddingBatchImage{b.ID.String(): {}}}).Error)
			}
			var writerPID int
			require.NoError(t, tx.Raw(`SELECT pg_backend_pid()`).Scan(&writerPID).Error)
			result := make(chan *httptest.ResponseRecorder, 1)
			go func() {
				result <- api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
			}()
			require.Eventually(t, func() bool {
				var waiting int64
				err := api.db.Raw(`SELECT count(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))`, writerPID).Scan(&waiting).Error
				require.NoError(t, err)
				return waiting > 0
			}, 3*time.Second, 10*time.Millisecond)
			require.NoError(t, tx.Commit().Error)
			closed = true
			response := <-result
			require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			assert.Equal(t, a, api.cardRow(t, a.ID))
			assert.Equal(t, b, api.cardRow(t, b.ID))
		})
	}
}

func TestCardMerge_WaitsForBinderClearThatHasReadItsSlot(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	owner := api.newUserToken(t)
	binder := newBinderCollection(t, api, owner)
	createBinder(t, api, owner, binder, 1, 2, 1)
	decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, 1, a.ID))
	decodeBinderPage(t, placeCardAt(api, owner, binder, 1, 1, 2, b.ID))
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	paused, resume := make(chan int, 1), make(chan struct{})
	var release sync.Once
	t.Cleanup(func() { release.Do(func() { close(resume) }) })
	// Pause the real clear after its reads, before PostgreSQL sees its first write.
	require.NoError(t, api.db.Callback().Delete().Before("gorm:delete").Register("pause-merge-slot-clear", func(tx *gorm.DB) {
		if tx.Statement.Table != "binder_slots" {
			return
		}
		var pid int
		if err := tx.Session(&gorm.Session{NewDB: true}).Raw("SELECT pg_backend_pid()").Scan(&pid).Error; err != nil {
			tx.Error = err
		}
		paused <- pid
		<-resume
	}))
	t.Cleanup(func() { assert.NoError(t, api.db.Callback().Delete().Remove("pause-merge-slot-clear")) })
	cleared := make(chan *httptest.ResponseRecorder, 1)
	go func() { cleared <- clearSlotAt(api, owner, binder, 1, 1, 2) }()
	var writerPID int
	select {
	case writerPID = <-paused:
	case <-time.After(3 * time.Second):
		t.Fatal("binder clear did not reach its first write")
	}
	require.Positive(t, writerPID)
	result := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		result <- api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	}()
	var response *httptest.ResponseRecorder
	require.Eventually(t, func() bool {
		select {
		case response = <-result:
			return true
		default:
		}
		var waiting int64
		require.NoError(t, api.db.Raw("SELECT count(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))", writerPID).Scan(&waiting).Error)
		return waiting > 0
	}, 3*time.Second, 10*time.Millisecond)
	release.Do(func() { close(resume) })
	clearResponse := <-cleared
	require.Equal(t, http.StatusOK, clearResponse.Code, clearResponse.Body.String())
	if response == nil {
		response = <-result
	}
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Equal(t, 1, masterQuantity(t, api, owner, a.ID))
	assert.Zero(t, masterQuantity(t, api, owner, b.ID))
	assert.Equal(t, a, api.cardRow(t, a.ID))
	assert.Equal(t, b, api.cardRow(t, b.ID))
	preview = previewMerge(t, api, c, body)
	response = api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, 1, masterQuantity(t, api, owner, a.ID))
	page := getPage(t, api, owner, binder, 1)
	assert.Equal(t, "empty", page.Data.Slots[1].State)
}

func TestCardMerge_PreservesProtectedMetadataImagesAndRepairEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	for _, tc := range []struct {
		name                               string
		aCreator, bCreator, aOwner, bOwner string
		chooseB, wantB                     bool
	}{
		{"equal Asia metadata keeps the Asia-created values", entity.SourcePokemonAsia, entity.SourceTCGCollector, entity.SourcePokemonAsia, entity.SourcePokemonAsia, false, false},
		{"retiring Admin edits", entity.SourcePokemonAsia, entity.SourceTCGCollector, entity.SourcePokemonAsia, entity.SourceAdmin, false, true},
		{"conflicting Admin edits prefer Asia", entity.SourcePokemonAsia, entity.SourceTCGCollector, entity.SourceAdmin, entity.SourceAdmin, false, false},
		{"no Asia requires explicit choice", entity.SourceTCGCollector, entity.SourceAdmin, entity.SourceAdmin, entity.SourceAdmin, true, true},
		{"two Asia creators require explicit choice", entity.SourcePokemonAsia, entity.SourcePokemonAsia, entity.SourceAdmin, entity.SourceAdmin, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", a.ID).Updates(map[string]any{"created_by": tc.aCreator, "updated_by": tc.aOwner, "name": "Protected A", "image_key": "cards/a/immutable", "image_version": "a-version", "raw": "A evidence"}).Error)
			require.NoError(t, api.db.Model(&entity.Card{}).Where("id = ?", b.ID).Updates(map[string]any{"created_by": tc.bCreator, "updated_by": tc.bOwner, "name": "Protected B", "illustrator": "B illustrator", "local_id": "B-number", "image_key": "cards/b/immutable", "image_version": "b-version", "rarity_id": c.otherRarity.ID, "attributes": `{"hp":100}`, "raw": "B evidence"}).Error)
			record := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "100/100", AcceptedNumber: "100/100", AcceptedExpansionSetID: &c.set.ID, CardID: &b.ID, Decision: "same", DecisionCardID: &b.ID, ReviewedVersion: "original-review", DecisionHistory: []entity.CardSourceDecision{{Decision: "pending", CardID: &b.ID, Name: "retained history"}}, Candidates: []entity.CardDuplicateCandidate{{CardID: &b.ID, Name: "retained candidate"}}}
			require.NoError(t, api.db.Create(&record).Error)
			a, b = api.cardRow(t, a.ID), api.cardRow(t, b.ID)
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			if tc.chooseB {
				automatic := previewMerge(t, api, c, body)
				require.Contains(t, automatic.BlockedReasons, "Choose the survivor explicitly")
				require.Nil(t, automatic.SurvivorID)
				body["survivor_id"] = b.ID
			}
			preview := previewMerge(t, api, c, body)
			require.Empty(t, preview.BlockedReasons)
			want := a
			if tc.wantB {
				want = b
			}
			require.NotNil(t, preview.ProposedOutcome)
			assert.Equal(t, want.Name, preview.ProposedOutcome.Name)
			assert.Equal(t, want.LocalID, preview.ProposedOutcome.LocalID)
			response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var result struct {
				Data dto.CardMergeResult `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
			survivor := api.cardRow(t, result.Data.SurvivorID)
			assert.Equal(t, want.Name, survivor.Name)
			assert.Equal(t, want.LocalID, survivor.LocalID)
			assert.Equal(t, want.Illustrator, survivor.Illustrator)
			assert.Equal(t, want.RarityID, survivor.RarityID)
			assert.Equal(t, want.Attributes, survivor.Attributes)
			assert.Equal(t, want.ImageKey, survivor.ImageKey)
			assert.Equal(t, want.ImageVersion, survivor.ImageVersion)
			assert.Equal(t, want.UpdatedBy, survivor.UpdatedBy)
			if tc.chooseB {
				assert.Equal(t, b.CreatedBy, survivor.CreatedBy)
			} else {
				assert.Equal(t, a.CreatedBy, survivor.CreatedBy)
			}
			sources := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
			require.Len(t, sources, 1)
			assert.Equal(t, &survivor.ID, sources[0].CardID)
			assert.Equal(t, &survivor.ID, sources[0].DecisionCardID)
			assert.Equal(t, &survivor.ID, sources[0].Candidates[0].CardID)
			assert.Equal(t, "100/100", sources[0].AcceptedNumber)
			assert.Equal(t, "retained history", sources[0].DecisionHistory[0].Name)
			assert.Equal(t, &b.ID, sources[0].DecisionHistory[0].CardID)
			var repair entity.CardMergeRepair
			require.NoError(t, api.db.First(&repair, "id = ?", result.Data.RepairID).Error)
			require.NotNil(t, repair.CompletedAt)
			assert.Contains(t, string(repair.Before), "A evidence")
			assert.Contains(t, string(repair.Before), "B evidence")
			assert.Contains(t, string(repair.After), survivor.ID.String())
			assert.Equal(t, &result.Data.RetiredID, repair.RetiredID)
		})
	}
}

func TestCardMerge_DefersUnfinishedPaidWorkOnEitherCard(t *testing.T) {
	api := catalogTestAPI(t)
	owner, profile := feedbackCaller(t, api)
	collection := feedbackCollection(t, api, owner)
	for _, kind := range []string{"batch_member", "batch_manifest", "batch_versions", "batch_outcomes", "unknown_paid_work", "collected_without_application"} {
		for _, side := range []string{"survivor", "retired"} {
			t.Run(kind+"/"+side, func(t *testing.T) {
				c := api.seedAdminCatalog(t)
				a, b := mergePair(t, api, c)
				card := b
				if side == "survivor" {
					card = a
				}
				body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
				require.NoError(t, api.db.Create(&entity.InventoryEntry{CollectionID: uuid.MustParse(collection), CardID: card.ID, Quantity: 2}).Error)
				require.NoError(t, api.db.Create(&entity.WishlistItem{ProfileID: uuid.MustParse(profile), CardID: card.ID, WantedQuantity: 2}).Error)
				original := previewMerge(t, api, c, body)
				require.Empty(t, original.BlockedReasons)
				batch := entity.EmbeddingBatch{JobName: "merge-" + uuid.NewString(), Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted}
				switch kind {
				case "batch_manifest":
					batch.Manifest = map[string]entity.EmbeddingBatchImage{card.ID.String(): {Key: card.ImageKey}}
				case "batch_versions":
					batch.ImageVersions = map[string]string{card.ID.String(): "paid-version"}
				case "batch_outcomes":
					batch.Outcomes = map[string]string{card.ID.String(): "pending"}
				case "unknown_paid_work":
					batch.State = "uncertain"
				case "collected_without_application":
					now := time.Now()
					batch.State, batch.CollectedAt = entity.EmbeddingBatchCollected, &now
					batch.Manifest = map[string]entity.EmbeddingBatchImage{card.ID.String(): {Key: card.ImageKey}}
				}
				require.NoError(t, api.db.Create(&batch).Error)
				t.Cleanup(func() { require.NoError(t, api.db.Delete(&batch).Error) })
				if kind == "batch_member" {
					require.NoError(t, api.db.Create(&entity.EmbeddingBatchCard{BatchID: batch.ID, CardID: card.ID, RequestCardID: card.ID}).Error)
				}
				blocked := previewMerge(t, api, c, body)
				assert.Contains(t, blocked.BlockedReasons, "Paid embedding work is unfinished or unresolved")
				assert.Positive(t, blocked.ReferenceCounts["unfinished_embedding_batches"])
				response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, blocked))
				require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
				stale := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, original))
				require.Equal(t, http.StatusConflict, stale.Code, stale.Body.String())
				assert.NotContains(t, string(mustJSON(t, blocked)), profile)
				assert.Equal(t, a, api.cardRow(t, a.ID))
				assert.Equal(t, b, api.cardRow(t, b.ID))
				assert.Equal(t, 2, masterQuantity(t, api, owner, card.ID))
				items, total := api.wishlist(t, owner, "?cardId="+card.ID.String())
				require.Equal(t, 1, total)
				assert.Equal(t, 2, items[0].WantedQuantity)
			})
		}
	}
}
