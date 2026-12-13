package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

func resolutionIngester(api testAPI) service.CardIngestionService {
	return service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
}

func TestCatalogResolveSameSourceRetainsIdentityAndReusesApproval(t *testing.T) {
	for _, protected := range []bool{false, true} {
		t.Run(map[bool]string{false: "Collector metadata", true: "Admin metadata"}[protected], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			ingestion := resolutionIngester(api)
			card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "100", Name: "Collector energy", Category: "Energi", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
			require.NoError(t, api.db.Create(&card).Error)
			if protected {
				code, _ := updateCard(t, api, c, card.ID, c.editBody("Admin name", "Energi"))
				require.Equal(t, http.StatusOK, code)
			}
			request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Asia energy", Category: "Energi"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-dark", Number: "DAR"}}
			held, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, "held", held.State)
			records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
			require.Len(t, records, 1)
			var body map[string]any
			raw, err := json.Marshal(records[0])
			require.NoError(t, err)
			require.NoError(t, json.Unmarshal(raw, &body))
			body = map[string]any{"expansionSetId": c.set.ID, "reviewVersion": body["reviewVersion"], "decision": "same", "cardId": card.ID}
			path := "/admin/card-source-records/" + records[0].ID.String() + "/resolve"
			for range 2 {
				response := api.Post(path, c.bearerHeader, body)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			}
			saved, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, card.ID, saved.Card.ID)
			assert.Equal(t, entity.SourceTCGCollector, saved.Card.CreatedBy)
			if protected {
				assert.Equal(t, "100", saved.Card.LocalID)
				assert.Equal(t, "Admin name", saved.Card.Name)
				assert.Equal(t, entity.SourceAdmin, saved.Card.UpdatedBy)
			} else {
				assert.Equal(t, "DAR", saved.Card.LocalID)
				assert.Equal(t, "Asia energy", saved.Card.Name)
				assert.Equal(t, entity.SourcePokemonAsia, saved.Card.UpdatedBy)
			}
			assert.Equal(t, http.StatusNotFound, api.Post(path, "", body).Code)
			assert.Equal(t, http.StatusNotFound, api.Post(path, bearer(api.tokenFor(t, "reader@example.com")), body).Code)
			records = sourceEvidence(t, api, c.bearerHeader, c.set.ID)
			require.Len(t, records, 1, "approval must not invent a number alias")
			require.NotNil(t, records[0].CardID)
			assert.Equal(t, card.ID, *records[0].CardID)
			assert.Equal(t, "asia-dark", records[0].UpstreamID)
			assert.Equal(t, "DAR", records[0].AcceptedNumber)
		})
	}
}

func TestCatalogReopenSavedDecisionRetainsEvidence(t *testing.T) {
	for _, decision := range []string{"same", "different"} {
		t.Run(decision, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			ingestion := resolutionIngester(api)
			candidate := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Candidate", Category: "Energi", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
			require.NoError(t, api.db.Create(&candidate).Error)
			request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Original evidence", Category: "Energi", Raw: "prior raw evidence"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "reopen", Number: "DAR", ReusedNumber: true}}
			_, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			path := "/admin/card-source-records/" + record.ID.String() + "/resolve"
			body := map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": decision}
			if decision == "same" {
				body["cardId"] = candidate.ID
			}
			response := api.Post(path, c.bearerHeader, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			saved := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			require.NotNil(t, saved.CardID)
			_, err = ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Empty(t, record.Reason, "unchanged reruns must reuse the decision")
			request.Card.Name, request.Card.Raw = "Current observation", "current raw evidence"
			_, err = ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			response = api.Post(path, c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "reopen"})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var envelope struct {
				Data map[string]any `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
			reopened := envelope.Data
			assert.Equal(t, "Current observation", reopened["name"])
			assert.Equal(t, "pending", reopened["decision"])
			assert.Equal(t, "review-pending", reopened["reason"])
			assert.Equal(t, saved.CardID.String(), reopened["cardId"])
			history, ok := reopened["decisionHistory"].([]any)
			require.True(t, ok, "saved evidence must remain visible")
			require.Len(t, history, 1)
			prior := history[0].(map[string]any)
			assert.Equal(t, decision, prior["decision"])
			assert.Equal(t, "DAR", prior["number"])
			assert.Equal(t, "Original evidence", prior["name"])
			assert.NotEmpty(t, prior["candidates"])
			assert.NotEmpty(t, prior["candidateCards"])
			assert.Equal(t, "prior raw evidence", prior["observation"].(map[string]any)["Raw"])
			_, err = ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Equal(t, "pending", record.Decision)
			assert.Equal(t, "review-pending", record.Reason)
			assert.Equal(t, saved.CardID, record.CardID)
		})
	}
}

func TestCatalogIdentityChangeHoldsAndConfirmsCorrection(t *testing.T) {
	for _, protected := range []bool{false, true} {
		t.Run(map[bool]string{false: "source metadata", true: "Admin metadata"}[protected], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			ingestion := resolutionIngester(api)
			request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Accepted printing", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "correction", Number: "001"}}
			first, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			require.False(t, first.Card.IsZero())
			if protected {
				code, _ := updateCard(t, api, c, first.Card.ID, c.editBody("Admin name", "Trainer"))
				require.Equal(t, http.StatusOK, code)
			}
			require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.Card{}).Where("id = ?", first.Card.ID).Update("image_key", "accepted-hosted-image").Error)
			request.Observation.Number, request.Card.LocalID = "1", "1"
			formatted, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			assert.NotEqual(t, "held", formatted.State, "numeric formatting is not identity evidence")
			assert.Equal(t, first.Card.ID, formatted.Card.ID)
			request.Observation.Number, request.Card.LocalID = "002/100", "002"
			request.Card.Name = "Changed observation"
			held, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			assert.Equal(t, "held", held.State)
			assert.Equal(t, "source-identity-changed", held.Reason)
			record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Equal(t, &first.Card.ID, record.CardID)
			assert.Equal(t, "1", record.AcceptedNumber)
			assert.Equal(t, "002/100", record.Number)
			require.NotNil(t, record.AcceptedCard)
			assert.Equal(t, first.Card.ID, record.AcceptedCard.ID)
			assert.Equal(t, "001", record.AcceptedCard.LocalID)
			assert.Equal(t, map[bool]string{false: "Accepted printing", true: "Admin name"}[protected], record.AcceptedCard.Name)
			assert.Equal(t, "Changed observation", record.Name)
			response := api.Get("/admin/cards?expansionSetId="+c.set.ID.String()+"&localId=001", c.bearerHeader)
			var before struct {
				Data dto.AdminCard `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &before))
			assert.Equal(t, "001", before.Data.LocalID)
			require.NotEmpty(t, before.Data.ImageURL)
			assert.Equal(t, before.Data.ImageURL, record.AcceptedCard.ImageURL)
			response = api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "same", "cardId": first.Card.ID})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			saved, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			assert.Equal(t, first.Card.ID, saved.Card.ID)
			if protected {
				assert.Equal(t, "001", saved.Card.LocalID)
				assert.Equal(t, "Admin name", saved.Card.Name)
			} else {
				assert.Equal(t, "002", saved.Card.LocalID)
			}
			record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Empty(t, record.Reason)
			assert.Equal(t, "002/100", record.AcceptedNumber)
			require.Len(t, record.DecisionHistory, 1)
			assert.Equal(t, "1", record.DecisionHistory[0].AcceptedNumber)
			assert.Equal(t, "002/100", record.DecisionHistory[0].Number)
		})
	}
}

func TestCatalogReopenRejectsChangedResolvedEvidence(t *testing.T) {
	for _, change := range []string{"observation", "Admin metadata", "candidate metadata", "accepted link"} {
		t.Run(change, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			ingestion := resolutionIngester(api)
			request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Evidence", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "stale", Number: "001", ReusedNumber: true}}
			candidate := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Candidate", Category: "Trainer", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
			require.NoError(t, api.db.Create(&candidate).Error)
			_, err := ingestion.Save(t.Context(), request)
			require.NoError(t, err)
			record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			path := "/admin/card-source-records/" + record.ID.String() + "/resolve"
			body := map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "different"}
			response := api.Post(path, c.bearerHeader, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			saved := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			require.NotNil(t, saved.CardID)
			reopen := map[string]any{"expansionSetId": c.set.ID, "reviewVersion": saved.ReviewVersion, "decision": "reopen"}
			switch change {
			case "observation":
				request.Card.Raw = "new evidence with the same name, number and image"
				_, err := ingestion.Save(t.Context(), request)
				require.NoError(t, err)
			case "Admin metadata":
				code, _ := updateCard(t, api, c, *saved.CardID, c.editBody("Evidence", "Energi"))
				require.Equal(t, http.StatusOK, code)
			case "candidate metadata":
				code, _ := updateCard(t, api, c, candidate.ID, c.editBody("Candidate", "Energi"))
				require.Equal(t, http.StatusOK, code)
			case "accepted link":
				// Arrange a merge's persisted link change; the merge operation belongs to a later ticket.
				other := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Survivor", Category: "Trainer", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
				require.NoError(t, api.db.Create(&other).Error)
				require.NoError(t, api.db.Model(&entity.CardSourceRecord{}).Where("id = ?", saved.ID).Update("card_id", other.ID).Error)
			}
			response = api.Post(path, c.bearerHeader, body)
			assert.Equal(t, http.StatusConflict, response.Code, "a repeated submission must recheck its evidence: %s", response.Body.String())
			response = api.Post(path, c.bearerHeader, reopen)
			assert.Equal(t, http.StatusConflict, response.Code, "reopening must also use current evidence: %s", response.Body.String())
		})
	}
}

func TestCatalogIdentityMoveCreatesDifferentCardWithoutMovingHoldings(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	require.NoError(t, api.db.Model(&c.set).Update("published", true).Error)
	otherSet := c.set
	otherSet.BaseEntity = crud.BaseEntity{}
	otherSet.Code, otherSet.Name = "SECOND", "Second set"
	require.NoError(t, api.db.Create(&otherSet).Error)
	ingestion := resolutionIngester(api)
	request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Owned printing", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "moving", Number: "001", ReusedNumber: true}}
	_, err := ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	path := "/admin/card-source-records/" + record.ID.String() + "/resolve"
	original := map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "different"}
	response := api.Post(path, c.bearerHeader, original)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	require.NotNil(t, record.CardID)
	ownedCardID := *record.CardID
	owner := bearer(api.newUserToken(t))
	response = api.Post("/collections", owner, map[string]any{"title": "Owned cards"})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	var collection collectionEnvelope
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &collection))
	response = api.Post("/collections/"+collection.Data.ID+"/entries", owner, map[string]any{"cardId": ownedCardID, "quantity": 4})
	require.Equal(t, http.StatusCreated, response.Code, response.Body.String())
	holdingsPath := "/inventory/cards/" + ownedCardID.String() + "/holdings"
	before := api.Get(holdingsPath, owner)
	require.Equal(t, http.StatusOK, before.Code, before.Body.String())
	request.Card.ExpansionSetID, request.Card.LocalID, request.Card.Name = otherSet.ID, "002", "Different printing"
	request.Observation.Number = "002"
	held, err := ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	assert.Equal(t, "source-identity-changed", held.Reason)
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	assert.Equal(t, &ownedCardID, record.CardID)
	assert.Equal(t, &c.set.ID, record.AcceptedExpansionSetID)
	assert.Equal(t, "001", record.AcceptedNumber)
	assert.Equal(t, "002", record.Number)
	assert.Equal(t, http.StatusNotFound, api.Post(path, c.bearerHeader, original).Code)
	response = api.Post(path, c.bearerHeader, map[string]any{"expansionSetId": otherSet.ID, "reviewVersion": record.ReviewVersion, "decision": "reopen"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	body := map[string]any{"expansionSetId": otherSet.ID, "reviewVersion": record.ReviewVersion, "decision": "same", "cardId": ownedCardID}
	response = api.Post(path, c.bearerHeader, body)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	body["decision"] = "different"
	delete(body, "cardId")
	response = api.Post(path, c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	saved, err := ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	assert.NotEqual(t, ownedCardID, saved.Card.ID)
	assert.Equal(t, otherSet.ID, saved.Card.ExpansionSetID)
	assert.Equal(t, "002", saved.Card.LocalID)
	after := api.Get(holdingsPath, owner)
	require.Equal(t, http.StatusOK, after.Code, after.Body.String())
	assert.JSONEq(t, before.Body.String(), after.Body.String())
	response = api.Get("/inventory/cards/"+saved.Card.ID.String()+"/holdings", owner)
	assert.JSONEq(t, `{"data":[]}`, response.Body.String())
	record = sourceEvidence(t, api, c.bearerHeader, otherSet.ID)[0]
	require.Len(t, record.DecisionHistory, 2)
	assert.Equal(t, "001", record.DecisionHistory[0].Number)
	assert.Equal(t, &ownedCardID, record.DecisionHistory[0].CardID)
	assert.Equal(t, &saved.Card.ID, record.DecisionHistory[1].CardID)
	assert.Equal(t, "Owned printing", record.DecisionHistory[0].Observation.Name)
	assert.Equal(t, &ownedCardID, record.DecisionHistory[1].AcceptedCardID)
	assert.Empty(t, record.Reason, "an unchanged rerun must reuse the new non-match")
}

func TestCatalogResolveOppositeSetMovesAvoidDeadlock(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	otherSet := c.set
	otherSet.BaseEntity = crud.BaseEntity{}
	otherSet.Code, otherSet.Name = "SECOND", "Second set"
	require.NoError(t, api.db.Create(&otherSet).Error)
	sets := []entity.ExpansionSet{c.set, otherSet}
	ingestion := resolutionIngester(api)
	requests := make([]dto.IngestCardRequest, 0, 2)
	for _, set := range sets {
		request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Owned printing", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: set.Code, Number: "001"}}
		_, err := ingestion.Save(t.Context(), request)
		require.NoError(t, err)
		requests = append(requests, request)
	}
	for i, request := range requests {
		request.Card.ExpansionSetID = sets[1-i].ID
		request.Card.LocalID, request.Observation.Number = "002", "002"
		held, err := ingestion.Save(t.Context(), request)
		require.NoError(t, err)
		require.Equal(t, "source-identity-changed", held.Reason)
	}
	var reviews []dto.CardSourceRecord
	for _, set := range sets {
		for _, record := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
			if record.ExpansionSetID == set.ID {
				reviews = append(reviews, record)
			}
		}
	}
	require.Len(t, reviews, 2)
	start := make(chan struct{})
	statuses := make(chan int, 2)
	var group errgroup.Group
	for _, record := range reviews {
		group.Go(func() error {
			<-start
			response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": record.ExpansionSetID, "reviewVersion": record.ReviewVersion, "decision": "pending"})
			statuses <- response.Code
			return nil
		})
	}
	close(start)
	require.NoError(t, group.Wait())
	results := []int{<-statuses, <-statuses}
	for _, status := range results {
		assert.Contains(t, []int{http.StatusOK, http.StatusConflict}, status, "a competing review must not fail with an internal error")
	}
	assert.Contains(t, results, http.StatusOK)
}

func TestCatalogResolveConcurrentDecisionsRejectsTheSecond(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	_, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "Concurrent review", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "concurrent-review", Number: "M-P", ReusedNumber: true}})
	require.NoError(t, err)
	record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	start := make(chan struct{})
	statuses := make(chan int, 2)
	var group errgroup.Group
	for _, decision := range []string{"different", "pending"} {
		group.Go(func() error {
			<-start
			response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": decision})
			statuses <- response.Code
			return nil
		})
	}
	close(start)
	require.NoError(t, group.Wait())
	assert.ElementsMatch(t, []int{http.StatusOK, http.StatusConflict}, []int{<-statuses, <-statuses})
}

func TestCatalogResolveDifferentPrintsWithSharedNumbers(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	ids := map[string]bool{}
	for _, upstream := range []string{"champion", "finalist", "top4"} {
		request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "Simbol Kemenangan", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: upstream, Number: "M-P", ReusedNumber: true}}
		held, err := ingestion.Save(t.Context(), request)
		require.NoError(t, err)
		require.Equal(t, "held", held.State)
		var record dto.CardSourceRecord
		for _, source := range sourceEvidence(t, api, c.bearerHeader, c.set.ID) {
			if source.UpstreamID == upstream {
				record = source
			}
		}
		path := "/admin/card-source-records/" + record.ID.String() + "/resolve"
		response := api.Post(path, c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "different"})
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		saved, err := ingestion.Save(t.Context(), request)
		require.NoError(t, err)
		require.False(t, saved.Card.IsZero())
		assert.Equal(t, "M-P", saved.Card.LocalID)
		assert.Equal(t, "Simbol Kemenangan", saved.Card.Name)
		assert.False(t, ids[saved.Card.ID.String()])
		ids[saved.Card.ID.String()] = true
		response = api.Get("/catalog/cards?cardId=" + saved.Card.ID.String())
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var visible searchCardsEnvelope
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &visible))
		require.Len(t, visible.Data, 1)
		assert.Equal(t, saved.Card.ID, visible.Data[0].ID)
	}
	require.Len(t, ids, 3)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 3)
	for _, record := range records {
		assert.Equal(t, "different", record.Decision)
		assert.Empty(t, record.Reason)
	}
	response := api.Get("/admin/cards?expansionSetId="+c.set.ID.String()+"&localId=M-P", c.bearerHeader)
	assert.Equal(t, http.StatusConflict, response.Code, "number-only Admin lookup must never select an arbitrary print")
}

func TestCatalogDiscoveryRequiresMetadataBeforeIdentityReview(t *testing.T) {
	for _, decision := range []string{"pending", "different", "same", "reopen"} {
		t.Run(decision, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Existing Card", Category: "Pokémon", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.Create(&target).Error)
			ingestion := resolutionIngester(api)
			require.NoError(t, ingestion.TrackSource(t.Context(), dto.CardSourceDiscovery{ExpansionSetID: c.set.ID, Source: entity.SourcePokemonAsia, UpstreamID: "missing-details", RarityID: c.promoRarity.ID}))
			record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			body := map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": decision}
			if decision == "same" {
				body["cardId"] = target.ID
			}
			response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, body)
			require.Equal(t, http.StatusUnprocessableEntity, response.Code, response.Body.String())
			assert.Contains(t, response.Body.String(), "Retry source ingestion before reviewing identity")
			current := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Equal(t, record.ReviewVersion, current.ReviewVersion)
			assert.Equal(t, "metadata-unavailable", current.Reason)
			assert.Equal(t, "unfinished", current.Work)
			assert.Empty(t, current.Decision)
			assert.Nil(t, current.CardID)
		})
	}
}

func TestCatalogPendingReviewSurvivesImageFailureRetry(t *testing.T) {
	for _, failure := range []string{"comparison", "fetch"} {
		t.Run(failure, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Unresolved print", Category: "Pokémon"}
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "pending-retry", ExpansionSetID: c.set.ID, Number: "001", ObservedCard: card, Reason: "comparison-image-failed", ComparisonFailed: failure == "comparison", ImageState: "unknown"}
			if failure == "fetch" {
				record.ImageState = "fetch-failed"
			}
			require.NoError(t, api.db.Create(&record).Error)
			before := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": before.ReviewVersion, "decision": "pending"})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Equal(t, "review", sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0].Work)
			result, err := resolutionIngester(api).Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: record.Source, UpstreamID: record.UpstreamID, Number: record.Number}})
			require.NoError(t, err)
			assert.Equal(t, "held", result.State)
			current := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Equal(t, "review-pending", current.Reason)
			assert.Equal(t, "review", current.Work)
			assert.Nil(t, current.CardID)
			var count int64
			require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", c.set.ID).Count(&count).Error)
			assert.Zero(t, count)
		})
	}
}

func TestCatalogResolvePendingRejectsStaleEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "First evidence", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "review", Number: "M-P", ReusedNumber: true}}
	_, err := ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	path := "/admin/card-source-records/" + record.ID.String() + "/resolve"
	body := map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "different"}
	request.Card.Name = "Changed evidence"
	_, err = ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	response := api.Post(path, c.bearerHeader, body)
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	body["reviewVersion"], body["decision"] = record.ReviewVersion, "pending"
	response = api.Post(path, c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	_, err = ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	assert.Nil(t, record.CardID)
	assert.Equal(t, "pending", record.Decision)
	assert.Equal(t, "review-pending", record.Reason)
	body["reviewVersion"], body["decision"] = record.ReviewVersion, "different"
	response = api.Post(path, c.bearerHeader, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	require.NotNil(t, record.CardID)
	assert.Equal(t, "different", record.Decision)
}

func TestCatalogResolveKnownReusedNumberNeverAutoLinksAnotherSource(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	request := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Champion", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "champion", Number: "001", ReusedNumber: true}}
	_, err := ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	record := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "different"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	request.Observation = dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "another-print", Number: "001"}
	result, err := ingestion.Save(t.Context(), request)
	require.NoError(t, err)
	assert.Equal(t, "held", result.State)
	assert.True(t, result.Card.IsZero(), "a number already known to be reused cannot establish identity")
}

func TestCatalogResolveLegacyReviewCanResumeMetadataIngestion(t *testing.T) {
	for _, decision := range []string{"same", "different"} {
		t.Run(decision, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			ingestion := resolutionIngester(api)
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "legacy", ExpansionSetID: c.set.ID, Number: "M-P", Name: "Legacy review", Reason: "number-reused-by-source", ImageState: "validated", ValidatedImageVersion: "saved-valid-image"}
			require.NoError(t, api.db.Create(&record).Error)
			body := map[string]any{"expansionSetId": c.set.ID, "decision": decision}
			if decision == "same" {
				target := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "100", Name: "Collector", Category: "Trainer", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
				require.NoError(t, api.db.Create(&target).Error)
				body["cardId"] = target.ID
			}
			body["reviewVersion"] = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0].ReviewVersion
			response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, body)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			approved := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
			assert.Equal(t, "unfinished", approved.Work, "validated images must not skip missing metadata")
			_, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, LocalID: "M-P"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "legacy", Number: "M-P", ReusedNumber: true}})
			require.NoError(t, err)
			assert.Equal(t, "metadata-unavailable", sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0].Reason)
			result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "Recovered metadata", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "legacy", Number: "M-P", ReusedNumber: true}})
			require.NoError(t, err)
			require.False(t, result.Card.IsZero())
			assert.Equal(t, "M-P", result.Card.LocalID)
			assert.Equal(t, "Recovered metadata", result.Card.Name)
		})
	}
}

func TestCatalogResolveExistingCardsRequiresMergeWithoutReassignment(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	first, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "first", Number: "001"}})
	require.NoError(t, err)
	other := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "100", Name: "Other", Category: "Trainer", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
	require.NoError(t, api.db.Create(&other).Error)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 1)
	record := records[0]
	response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": record.ReviewVersion, "decision": "same", "cardId": other.ID})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	record = sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0]
	require.NotNil(t, record.CardID)
	assert.Equal(t, first.Card.ID, *record.CardID)
	assert.Equal(t, "same", record.Decision)
	assert.Equal(t, "card-merge-required", record.Reason)
	require.NotNil(t, record.DecisionCardID)
	assert.Equal(t, other.ID, *record.DecisionCardID)
	assert.Equal(t, "First", api.cardRow(t, first.Card.ID).Name)
	assert.Equal(t, "Other", api.cardRow(t, other.ID).Name)
}

func TestCatalogResolveConcurrentArrivalsShareOneSafeIdentity(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	results := make(chan dto.IngestCardResult, 2)
	group, ctx := errgroup.WithContext(t.Context())
	for _, source := range []string{entity.SourcePokemonAsia, entity.SourceTCGCollector} {
		group.Go(func() error {
			result, err := ingestion.Save(ctx, dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Safe exact number", Category: "Trainer"}, Observation: dto.CardSourceObservation{Source: source, UpstreamID: source, Number: "001"}})
			if err == nil {
				results <- result
			}
			return err
		})
	}
	require.NoError(t, group.Wait())
	close(results)
	var identity string
	for result := range results {
		require.False(t, result.Card.IsZero())
		if identity == "" {
			identity = result.Card.ID.String()
		}
		assert.Equal(t, identity, result.Card.ID.String())
	}
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 2)
	for _, record := range records {
		require.NotNil(t, record.CardID)
		assert.Equal(t, identity, record.CardID.String())
	}
}

func TestCatalogResolveReusedSourceNumberIncludesIncomingIdentity(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := resolutionIngester(api)
	old := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Promoted energy", Category: "Energi", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.Create(&old).Error)
	source := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "old-100", ExpansionSetID: c.set.ID, Number: "100", CardID: &old.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "100"}
	require.NoError(t, api.db.Create(&source).Error)
	other := old
	other.BaseEntity = crud.BaseEntity{}
	other.LocalID = "100"
	require.NoError(t, api.db.Create(&other).Error)
	result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "100", Name: "New Collector identity", Category: "Energi"}, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "new-100", Number: "100"}})
	require.NoError(t, err)
	assert.Equal(t, "held", result.State)
	assert.True(t, result.Card.IsZero())
}

func TestCatalogResolveCollectorSharedNumberApprovalFetchesMissingMetadata(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"R/RGB", "R/RGB"}, "v1"))
	ingestion := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
	_, err := ingestion.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	for _, upstream := range []string{"1", "2"} {
		for _, record := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
			if record.UpstreamID != upstream {
				continue
			}
			response := api.Post("/admin/card-source-records/"+record.ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": set.ID, "reviewVersion": record.ReviewVersion, "decision": "different"})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		}
	}
	report, err := ingestion.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	sf, cf := report.Failures()
	require.Zero(t, sf+cf)
	records := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, records, 2)
	for _, record := range records {
		require.NotNil(t, record.CardID, "approved source must reach detail ingestion")
		assert.Equal(t, "R/RGB", api.cardRow(t, *record.CardID).LocalID)
	}
	assert.NotEqual(t, *records[0].CardID, *records[1].CardID)
}
