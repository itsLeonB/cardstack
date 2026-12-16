package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCardMatchBatchSameCoversWholeSet(t *testing.T) {
	api := catalogTestAPI(t)
	c, other := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	cards := []entity.Card{
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First displayed target"},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Later target"},
		{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: "003", Name: "Wrong set"},
	}
	for range 300 {
		cards = append(cards, entity.Card{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: uuid.NewString(), Name: "Other set candidate"})
	}
	for i := range cards {
		cards[i].CreatedBy, cards[i].UpdatedBy = entity.SourcePokemonAsia, entity.SourcePokemonAsia
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&cards).Error)
	records := make([]entity.CardSourceRecord, 300)
	missing := uuid.New()
	for i := range records {
		records[i] = entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Observed printed Card", Category: "Pokémon"}, Candidates: []entity.CardDuplicateCandidate{
			{CardID: &missing}, {CardID: &cards[i+3].ID}, {CardID: &cards[2].ID}, {CardID: &cards[0].ID}, {CardID: &cards[1].ID},
		}}
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
	saved := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "saved", ExpansionSetID: c.set.ID, Number: "001", Reason: "source-identity-changed", Decision: "different"}
	elsewhere := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "elsewhere", ExpansionSetID: other.set.ID, Number: "001", Reason: "review-pending"}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&saved).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Create(&elsewhere).Error)
	body := map[string]any{"expansionSetId": c.set.ID, "decision": "same"}
	response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var preview struct {
		Data struct {
			Count   int    `json:"count"`
			Version string `json:"version"`
			Reviews []struct {
				Review dto.CardSourceRecord `json:"review"`
				Target dto.AdminCard        `json:"target"`
			} `json:"reviews"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
	assert.Equal(t, 300, preview.Data.Count)
	require.Len(t, preview.Data.Reviews, 300)
	for _, item := range preview.Data.Reviews {
		assert.Equal(t, cards[0].ID, item.Target.ID)
	}
	body["version"] = preview.Data.Version
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result struct {
		Data dto.CardReviewBatchResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	assert.Equal(t, 300, result.Data.Count)
	require.Len(t, result.Data.Reviews, 300)
	evidence := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, evidence, 301)
	for _, record := range evidence {
		if record.ID == saved.ID {
			assert.Equal(t, "different", record.Decision)
			assert.Nil(t, record.CardID)
			continue
		}
		assert.Equal(t, "same", record.Decision)
		require.NotNil(t, record.CardID)
		assert.Equal(t, cards[0].ID, *record.CardID)
		require.Len(t, record.DecisionHistory, 1)
		history := record.DecisionHistory[0]
		require.Len(t, history.CandidateCards, 4)
		assert.Equal(t, cards[2].ID, history.CandidateCards[1].ID)
		assert.Equal(t, cards[0].ID, history.CandidateCards[2].ID)
		assert.Equal(t, cards[1].ID, history.CandidateCards[3].ID)
	}
	evidence = sourceEvidence(t, api, c.bearerHeader, other.set.ID)
	require.Len(t, evidence, 1)
	assert.Empty(t, evidence[0].Decision)
	assert.Equal(t, http.StatusNotFound, api.Post("/admin/card-match-reviews/preview", body).Code)
	assert.Equal(t, http.StatusNotFound, api.Post("/admin/card-match-reviews/resolve", body).Code)
}

func TestCardMatchBatchDifferentCreatesDistinctCardsNow(t *testing.T) {
	api := catalogTestAPI(t)
	c, other := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	accepted := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "old", Name: "Original Card", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&accepted).Error)
	records := []entity.CardSourceRecord{
		{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First print", Category: "Pokémon"}},
		{Source: entity.SourcePokemonAsia, UpstreamID: "moved", ExpansionSetID: other.set.ID, Number: "001", Reason: "source-identity-changed", CardID: &accepted.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "old", ObservedCard: entity.Card{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: "001", Name: "Moved print", Category: "Pokémon"}},
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
	body := map[string]any{"expansionSetId": c.set.ID, "decision": "different"}
	response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var preview struct {
		Data dto.CardReviewBatchPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
	require.Equal(t, 2, preview.Data.Count, "accepted-set filter also includes moved observations")
	body["version"] = preview.Data.Version
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var result struct {
		Data dto.CardReviewBatchResult `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
	assert.Equal(t, 2, result.Data.Count)
	require.Len(t, result.Data.Reviews, 2)
	first := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	second := sourceEvidence(t, api, c.bearerHeader, other.set.ID)
	require.Len(t, first, 1)
	require.Len(t, second, 1)
	require.NotNil(t, first[0].AcceptedCard)
	require.NotNil(t, second[0].AcceptedCard)
	assert.Equal(t, "different", first[0].Decision)
	assert.Equal(t, "different", second[0].Decision)
	assert.Equal(t, "First print", first[0].AcceptedCard.Name)
	assert.Equal(t, "Moved print", second[0].AcceptedCard.Name)
	assert.NotEqual(t, accepted.ID, first[0].AcceptedCard.ID)
	assert.NotEqual(t, accepted.ID, second[0].AcceptedCard.ID)
	assert.NotEqual(t, first[0].AcceptedCard.ID, second[0].AcceptedCard.ID)
	assert.Empty(t, first[0].Reason)
	assert.Empty(t, second[0].Reason)
	assert.ElementsMatch(t, []dto.CardSourceRecord{first[0], second[0]}, result.Data.Reviews)
}

func TestCardMatchBatchBlocksIncompleteReview(t *testing.T) {
	for _, decision := range []string{"same", "different"} {
		t.Run(decision, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Target", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&target).Error)
			records := []entity.CardSourceRecord{
				{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", Candidates: []entity.CardDuplicateCandidate{{CardID: &target.ID}}, ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First print", Category: "Pokémon"}},
				{Source: entity.SourcePokemonAsia, UpstreamID: "second", ExpansionSetID: c.set.ID, Number: "002", Reason: "review-pending", Candidates: []entity.CardDuplicateCandidate{{CardID: &target.ID}}},
			}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
			response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": decision})
			require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			evidence := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
			require.Len(t, evidence, 2)
			for _, record := range evidence {
				assert.Empty(t, record.Decision)
				assert.Nil(t, record.CardID)
			}
		})
	}
}

func TestCardMatchBatchRequiresCompleteMetadata(t *testing.T) {
	for _, decision := range []string{"same", "different"} {
		for _, field := range []string{"number", "set", "localID", "name", "rarity", "category", "invalid-category"} {
			t.Run(decision+"/"+field, func(t *testing.T) {
				api := catalogTestAPI(t)
				c := api.seedAdminCatalog(t)
				target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Target", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
				require.NoError(t, api.db.WithContext(t.Context()).Create(&target).Error)
				record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "incomplete", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", Candidates: []entity.CardDuplicateCandidate{{CardID: &target.ID}}, ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Print", Category: "Pokémon"}}
				switch field {
				case "number":
					record.Number = " "
				case "set":
					record.ObservedCard.ExpansionSetID = uuid.New()
				case "localID":
					record.ObservedCard.LocalID = ""
				case "name":
					record.ObservedCard.Name = " "
				case "rarity":
					record.ObservedCard.RarityID = uuid.Nil
				case "category":
					record.ObservedCard.Category = ""
				case "invalid-category":
					record.ObservedCard.Category = "invalid"
				}
				require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
				response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": decision})
				require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
				current := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
				assert.Empty(t, current.Decision)
				assert.Equal(t, "review-pending", current.Reason)
				assert.Nil(t, current.CardID)
			})
		}
	}
}

func TestCardMatchBatchSameRejectsConflictingPrintedNumbersBeforeWrites(t *testing.T) {
	for _, equal := range []bool{false, true} {
		t.Run(map[bool]string{false: "conflict", true: "equal"}[equal], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "old", Name: "Accepted", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&target).Error)
			alternative := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "candidate", Name: "Alternative", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&alternative).Error)
			records := []entity.CardSourceRecord{}
			for i, number := range []string{"001", "002"} {
				if equal {
					number = "001"
				}
				records = append(records, entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: []string{"first", "second"}[i], ExpansionSetID: c.set.ID, Number: number, Reason: "review-pending", CardID: &target.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "old", Candidates: []entity.CardDuplicateCandidate{{CardID: &alternative.ID}}, ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: number, Name: "Observed", Category: "Pokémon"}})
			}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
			body := map[string]any{"expansionSetId": c.set.ID, "decision": "same"}
			response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var preview struct {
				Data dto.CardReviewBatchPreview `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
			for _, item := range preview.Data.Reviews {
				require.NotNil(t, item.Target)
				assert.Equal(t, target.ID, item.Target.ID, "accepted target takes precedence")
			}
			if !equal {
				// A write fault proves the conflict check runs before any source or Card write.
				require.NoError(t, api.db.WithContext(t.Context()).Exec(`CREATE FUNCTION reject_batch_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'unexpected write'; END $$`).Error)
				require.NoError(t, api.db.WithContext(t.Context()).Exec("CREATE TRIGGER reject_batch_write BEFORE UPDATE ON card_source_records FOR EACH ROW EXECUTE FUNCTION reject_batch_write()").Error)
			}
			body["version"] = preview.Data.Version
			response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
			if equal {
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				var result struct {
					Data dto.CardReviewBatchResult `json:"data"`
				}
				require.NoError(t, json.Unmarshal(response.Body.Bytes(), &result))
				require.Len(t, result.Data.Reviews, 2)
				assert.Equal(t, 2, result.Data.Count)
				for _, item := range result.Data.Reviews {
					assert.Equal(t, "same", item.Decision)
					assert.Empty(t, item.Reason)
					require.NotNil(t, item.AcceptedCard)
					assert.Equal(t, "001", item.AcceptedCard.LocalID)
					assert.NotEmpty(t, item.ReviewVersion)
				}
			} else {
				require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
				for _, item := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
					assert.Empty(t, item.Decision)
					assert.Empty(t, item.DecisionHistory)
					assert.Equal(t, "review-pending", item.Reason)
				}
			}
		})
	}
}

func TestCardMatchBatchRejectsChangedSnapshot(t *testing.T) {
	for _, change := range []string{"evidence", "metadata", "queue", "single-resolution"} {
		t.Run(change, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Target", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&target).Error)
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", Candidates: []entity.CardDuplicateCandidate{{CardID: &target.ID}}, ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Print", Category: "Pokémon"}}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
			body := map[string]any{"expansionSetId": c.set.ID, "decision": "same"}
			response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var preview struct {
				Data dto.CardReviewBatchPreview `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
			switch change {
			case "evidence":
				require.NoError(t, api.db.WithContext(t.Context()).Model(&record).Update("name", "New observation").Error)
			case "metadata":
				record.ObservedCard.Name = ""
				require.NoError(t, api.db.WithContext(t.Context()).Model(&record).Update("observed_card", record.ObservedCard).Error)
			case "queue":
				added := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "added", ExpansionSetID: c.set.ID, Number: "002", Reason: "review-pending", Candidates: record.Candidates}
				require.NoError(t, api.db.WithContext(t.Context()).Create(&added).Error)
			case "single-resolution":
				response = api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": "pending", "reviewVersion": preview.Data.Reviews[0].Review.ReviewVersion})
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				// Change an actual decision so the queue and source evidence differ.
				current := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
				response = api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": "same", "cardId": target.ID, "reviewVersion": current[0].ReviewVersion})
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			}
			body["version"] = preview.Data.Version
			response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
			require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			if change != "single-resolution" {
				for _, source := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
					assert.Empty(t, source.Decision)
					assert.Nil(t, source.CardID)
				}
			}
		})
	}
}

func TestCardMatchBatchRollsBackEarlierCardCreation(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	records := []entity.CardSourceRecord{
		{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First print", Category: "Pokémon"}},
		{Source: entity.SourcePokemonAsia, UpstreamID: "second", ExpansionSetID: c.set.ID, Number: "002", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Second print", Category: "Pokémon"}},
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
	body := map[string]any{"expansionSetId": c.set.ID, "decision": "different"}
	response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var preview struct {
		Data dto.CardReviewBatchPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
	require.NoError(t, api.db.WithContext(t.Context()).Exec(`CREATE FUNCTION reject_second_card() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.name = 'Second print' THEN RAISE EXCEPTION 'injected Card write failure'; END IF; RETURN NEW; END $$`).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Exec(`CREATE TRIGGER reject_second_card BEFORE INSERT ON cards FOR EACH ROW EXECUTE FUNCTION reject_second_card()`).Error)
	body["version"] = preview.Data.Version
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	for _, record := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
		assert.Empty(t, record.Decision)
		assert.Nil(t, record.CardID)
		assert.Empty(t, record.DecisionHistory)
	}
	// Removing the fault makes the same receipt usable: neither evidence nor Cards survived rollback.
	require.NoError(t, api.db.WithContext(t.Context()).Exec("DROP TRIGGER reject_second_card ON cards").Error)
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	for _, record := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
		assert.Equal(t, "different", record.Decision)
		require.NotNil(t, record.CardID)
	}
}

func TestCardMatchBatchSameRejectsMovedSourceAndAllowsReopen(t *testing.T) {
	api := catalogTestAPI(t)
	c, other := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	cards := []entity.Card{
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Accepted Card", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
		{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: "002", Name: "Current set candidate", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&cards).Error)
	record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "moved", ExpansionSetID: other.set.ID, Number: "002", Reason: "source-identity-changed", CardID: &cards[0].ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "001", Candidates: []entity.CardDuplicateCandidate{{CardID: &cards[1].ID}}, ObservedCard: entity.Card{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: "002", Name: "Moved print", Category: "Pokémon"}}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
	for _, setID := range []uuid.UUID{c.set.ID, other.set.ID} {
		response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, map[string]any{"expansionSetId": setID, "decision": "same"})
		require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	}
	current := sourceEvidence(t, api, c.bearerHeader, other.set.ID)[0]
	path := "/admin/card-source-records/" + record.ID.String() + "/resolve"
	response := api.Post(path, c.bearerHeader, map[string]any{"expansionSetId": other.set.ID, "decision": "same", "cardId": cards[1].ID, "reviewVersion": current.ReviewVersion})
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	current = sourceEvidence(t, api, c.bearerHeader, other.set.ID)[0]
	assert.Empty(t, current.Decision)
	assert.Equal(t, "source-identity-changed", current.Reason)
	// Old impossible proposals must remain recoverable.
	require.NoError(t, api.db.WithContext(t.Context()).Model(&record).Updates(map[string]any{"decision": "same", "decision_card_id": cards[1].ID, "reason": "card-merge-required"}).Error)
	current = sourceEvidence(t, api, c.bearerHeader, other.set.ID)[0]
	response = api.Post(path, c.bearerHeader, map[string]any{"expansionSetId": other.set.ID, "decision": "reopen", "reviewVersion": current.ReviewVersion})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	current = sourceEvidence(t, api, c.bearerHeader, other.set.ID)[0]
	assert.Equal(t, "pending", current.Decision)
	assert.Equal(t, "review-pending", current.Reason)
	assert.Equal(t, &cards[0].ID, current.CardID)
}

func TestCardMatchBatchEmptyPreview(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	for _, decision := range []string{"same", "different"} {
		response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": decision})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var preview struct {
			Data dto.CardReviewBatchPreview `json:"data"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
		assert.Zero(t, preview.Data.Count)
		assert.Empty(t, preview.Data.Reviews)
		assert.NotEmpty(t, preview.Data.Version)
	}
}

func TestCardMatchBatchLeavesMergeFollowupsInQueue(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	cards := []entity.Card{
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Accepted", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Proposed", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&cards).Error)
	record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "merge", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", CardID: &cards[0].ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "001", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Observed", Category: "Pokémon"}}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
	current := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": "same", "cardId": cards[1].ID, "reviewVersion": current.ReviewVersion})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var saved struct {
		Data dto.CardSourceRecord `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &saved))
	assert.Equal(t, "card-merge-required", saved.Data.Reason)
	assert.Equal(t, "review", saved.Data.Work)
	assert.Equal(t, &cards[0].ID, saved.Data.CardID)
	assert.Equal(t, &cards[1].ID, saved.Data.DecisionCardID)
	for _, decision := range []string{"same", "different"} {
		response = api.Post("/admin/card-match-reviews/preview", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": decision})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var preview struct {
			Data dto.CardReviewBatchPreview `json:"data"`
		}
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
		assert.Zero(t, preview.Data.Count, "a saved merge proposal needs individual followup, not another bulk decision")
	}
	response = api.Get("/admin/card-match-reviews?view=pending&expansionSetId="+c.set.ID.String(), c.bearerHeader)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var queue struct {
		Data []dto.CardSourceRecord `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &queue))
	require.Len(t, queue.Data, 1)
	assert.Equal(t, record.ID, queue.Data[0].ID)
	assert.Equal(t, "card-merge-required", queue.Data[0].Reason)
}
