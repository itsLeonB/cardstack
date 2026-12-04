package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/sync/errgroup"
)

func resolutionIngester(api testAPI) service.CardIngestionService {
	return service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(), crud.NewRepository[entity.CardEmbedding](api.db), api.store)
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
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "legacy", ExpansionSetID: c.set.ID, Number: "M-P", Name: "Legacy review", Reason: "number-reused-by-source"}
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
