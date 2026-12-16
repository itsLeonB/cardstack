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
	for i := range cards {
		cards[i].CreatedBy, cards[i].UpdatedBy = entity.SourcePokemonAsia, entity.SourcePokemonAsia
	}
	require.NoError(t, api.db.Create(&cards).Error)
	records := make([]entity.CardSourceRecord, 300)
	missing := uuid.New()
	for i := range records {
		records[i] = entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: uuid.NewString(), ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Observed printed Card", Category: "Pokémon"}, Candidates: []entity.CardDuplicateCandidate{
			{CardID: &missing}, {CardID: &cards[2].ID}, {CardID: &cards[0].ID}, {CardID: &cards[1].ID},
		}}
	}
	require.NoError(t, api.db.Create(&records).Error)
	saved := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "saved", ExpansionSetID: c.set.ID, Number: "001", Reason: "source-identity-changed", Decision: "different"}
	elsewhere := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "elsewhere", ExpansionSetID: other.set.ID, Number: "001", Reason: "review-pending"}
	require.NoError(t, api.db.Create(&saved).Error)
	require.NoError(t, api.db.Create(&elsewhere).Error)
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
	require.NoError(t, api.db.Create(&accepted).Error)
	records := []entity.CardSourceRecord{
		{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First print", Category: "Pokémon"}},
		{Source: entity.SourcePokemonAsia, UpstreamID: "moved", ExpansionSetID: other.set.ID, Number: "001", Reason: "source-identity-changed", CardID: &accepted.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "old", ObservedCard: entity.Card{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: "001", Name: "Moved print", Category: "Pokémon"}},
	}
	require.NoError(t, api.db.Create(&records).Error)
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
}

func TestCardMatchBatchBlocksIncompleteReview(t *testing.T) {
	for _, decision := range []string{"same", "different"} {
		t.Run(decision, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Target", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.Create(&target).Error)
			records := []entity.CardSourceRecord{
				{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", Candidates: []entity.CardDuplicateCandidate{{CardID: &target.ID}}, ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First print", Category: "Pokémon"}},
				{Source: entity.SourcePokemonAsia, UpstreamID: "second", ExpansionSetID: c.set.ID, Number: "002", Reason: "review-pending"},
			}
			require.NoError(t, api.db.Create(&records).Error)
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

func TestCardMatchBatchDifferentRequiresValidCategory(t *testing.T) {
	for _, category := range []string{"", "invalid"} {
		t.Run(category, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "missing-category", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", ObservedCard: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Incomplete print", Category: category}}
			require.NoError(t, api.db.Create(&record).Error)
			response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "decision": "different"})
			require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			evidence := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
			require.Len(t, evidence, 1)
			assert.Empty(t, evidence[0].Decision)
			assert.Nil(t, evidence[0].CardID)
		})
	}
}

func TestCardMatchBatchRejectsChangedSnapshot(t *testing.T) {
	for _, change := range []string{"evidence", "queue", "single-resolution"} {
		t.Run(change, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Target", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.Create(&target).Error)
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", Candidates: []entity.CardDuplicateCandidate{{CardID: &target.ID}}}
			require.NoError(t, api.db.Create(&record).Error)
			body := map[string]any{"expansionSetId": c.set.ID, "decision": "same"}
			response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var preview struct {
				Data dto.CardReviewBatchPreview `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
			switch change {
			case "evidence":
				require.NoError(t, api.db.Model(&record).Update("name", "New observation").Error)
			case "queue":
				added := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "added", ExpansionSetID: c.set.ID, Number: "002", Reason: "review-pending", Candidates: record.Candidates}
				require.NoError(t, api.db.Create(&added).Error)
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
	require.NoError(t, api.db.Create(&records).Error)
	body := map[string]any{"expansionSetId": c.set.ID, "decision": "different"}
	response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var preview struct {
		Data dto.CardReviewBatchPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
	require.NoError(t, api.db.Exec(`CREATE FUNCTION reject_second_card() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN IF NEW.name = 'Second print' THEN RAISE EXCEPTION 'injected Card write failure'; END IF; RETURN NEW; END $$`).Error)
	require.NoError(t, api.db.Exec(`CREATE TRIGGER reject_second_card BEFORE INSERT ON cards FOR EACH ROW EXECUTE FUNCTION reject_second_card()`).Error)
	body["version"] = preview.Data.Version
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusInternalServerError, response.Code, response.Body.String())
	for _, record := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
		assert.Empty(t, record.Decision)
		assert.Nil(t, record.CardID)
		assert.Empty(t, record.DecisionHistory)
	}
	// Removing the fault makes the same receipt usable: neither evidence nor Cards survived rollback.
	require.NoError(t, api.db.Exec("DROP TRIGGER reject_second_card ON cards").Error)
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	for _, record := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
		assert.Equal(t, "different", record.Decision)
		require.NotNil(t, record.CardID)
	}
}

func TestCardMatchBatchSameUsesCurrentSetAndNeverMergesCards(t *testing.T) {
	api := catalogTestAPI(t)
	c, other := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	cards := []entity.Card{
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Accepted first", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Later candidate", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
		{ExpansionSetID: other.set.ID, RarityID: other.promoRarity.ID, LocalID: "003", Name: "Current set target", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia},
	}
	require.NoError(t, api.db.Create(&cards).Error)
	records := []entity.CardSourceRecord{
		{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "001", Reason: "review-pending", CardID: &cards[0].ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "001", Candidates: []entity.CardDuplicateCandidate{{CardID: &cards[1].ID}}},
		{Source: entity.SourcePokemonAsia, UpstreamID: "moved", ExpansionSetID: other.set.ID, Number: "003", Reason: "source-identity-changed", CardID: &cards[1].ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "002", Candidates: []entity.CardDuplicateCandidate{{CardID: &cards[0].ID}, {CardID: &cards[2].ID}}},
	}
	require.NoError(t, api.db.Create(&records).Error)
	body := map[string]any{"expansionSetId": c.set.ID, "decision": "same"}
	response := api.Post("/admin/card-match-reviews/preview", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var preview struct {
		Data dto.CardReviewBatchPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &preview))
	require.Len(t, preview.Data.Reviews, 2)
	require.NotNil(t, preview.Data.Reviews[0].Target)
	require.NotNil(t, preview.Data.Reviews[1].Target)
	assert.Equal(t, cards[0].ID, preview.Data.Reviews[0].Target.ID, "accepted Card is displayed before candidates")
	assert.Equal(t, cards[2].ID, preview.Data.Reviews[1].Target.ID, "accepted-set membership does not change the source's current-set target rule")
	body["version"] = preview.Data.Version
	response = api.Post("/admin/card-match-reviews/resolve", c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	evidence := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, evidence, 2)
	assert.Equal(t, "same", evidence[0].Decision)
	assert.Equal(t, "card-merge-required", evidence[1].Reason)
	require.NotNil(t, evidence[1].CardID)
	assert.Equal(t, cards[1].ID, *evidence[1].CardID, "accepted Card stays intact until a separate guarded merge")
	require.NotNil(t, evidence[1].DecisionCardID)
	assert.Equal(t, cards[2].ID, *evidence[1].DecisionCardID)
}
