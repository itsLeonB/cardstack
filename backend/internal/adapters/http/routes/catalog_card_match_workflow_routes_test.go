package routes

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGlobalCardMatchReviewsUseCurrentSetEvidenceOnce(t *testing.T) {
	api := catalogTestAPI(t)
	first, second := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	card := entity.Card{ExpansionSetID: first.set.ID, RarityID: first.promoRarity.ID, LocalID: "001", Name: "Accepted Card", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.Create(&card).Error)
	moved := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "moved", ExpansionSetID: second.set.ID, Number: "002", Name: "Moved observation", CardID: &card.ID, AcceptedExpansionSetID: &first.set.ID, AcceptedNumber: "001", Reason: "source-identity-changed", Decision: "pending"}
	held := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "held", ExpansionSetID: first.set.ID, Number: "003", Name: "Held observation", Reason: "review-pending", Decision: "pending"}
	moved.Candidates = append(moved.Candidates, entity.CardDuplicateCandidate{CardID: &card.ID, Source: entity.SourcePokemonAsia, Name: card.Name, Number: card.LocalID})
	require.NoError(t, api.db.Create(&moved).Error)
	require.NoError(t, api.db.Create(&held).Error)
	response := api.Get("/admin/card-source-records", first.bearerHeader)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var global struct {
		Data []dto.CardSourceRecord `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &global))
	require.Len(t, global.Data, 2, "a moved observation appears once, not once per accepted and observed set")
	current := sourceEvidence(t, api, first.bearerHeader, second.set.ID)
	require.Len(t, current, 1)
	var globalMoved dto.CardSourceRecord
	for _, record := range global.Data {
		if record.ID == moved.ID {
			globalMoved = record
		}
	}
	require.Equal(t, current[0], globalMoved)
	require.Len(t, globalMoved.Candidates, 1)
	require.NotNil(t, globalMoved.Candidates[0].ExpansionSetID)
	assert.Equal(t, first.set.ID, *globalMoved.Candidates[0].ExpansionSetID, "candidate evidence uses its actual set, not the moved observation set")
	response = api.Post("/admin/card-source-records/"+moved.ID.String()+"/resolve", first.bearerHeader, map[string]any{"expansionSetId": second.set.ID, "reviewVersion": globalMoved.ReviewVersion, "decision": "pending"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, first.set.ID, api.cardRow(t, card.ID).ExpansionSetID)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/card-source-records").Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/card-source-records", bearer(api.tokenFor(t, "reader@example.com"))).Code)
}

func TestCatalogIngestionCountsCardsApartFromSourceImageGaps(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	cards := []entity.Card{
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Collector fallback", ImageKey: "collector-hosted", ImageVersion: "v1"},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Both sources lack images"},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "003", Name: "Legacy missing image"},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "004", Name: "Legacy hosted image", ImageKey: "legacy-hosted"},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "005", Name: "Untrusted staging upload", ImageUploadPending: true},
		{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "006", Name: "Preserved image during upload", ImageKey: "immutable-admin-image", ImageUploadPending: true},
	}
	for i := range cards {
		cards[i].CreatedBy, cards[i].UpdatedBy = entity.SourcePokemonAsia, entity.SourcePokemonAsia
	}
	require.NoError(t, api.db.Create(&cards).Error)
	require.NoError(t, api.db.Model(&cards[4]).Update("image_key", "cards/"+cards[4].ID.String()).Error)
	for i := range 2 {
		for _, source := range []string{entity.SourcePokemonAsia, entity.SourceTCGCollector} {
			card := cards[i]
			record := entity.CardSourceRecord{ExpansionSetID: c.set.ID, Source: source, UpstreamID: uuid.NewString(), Number: card.LocalID, CardID: &card.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: card.LocalID}
			if i == 0 && source == entity.SourceTCGCollector {
				record.ImageState, record.HostedImageKey, record.HostedImageVersion, record.ValidatedImageVersion = "hosted", card.ImageKey, "v1", "v1"
			}
			if i == 1 && source == entity.SourcePokemonAsia {
				record.ImageURL = "https://asia.pokemon-card.com/no_image.png"
			}
			require.NoError(t, api.db.Create(&record).Error)
		}
	}
	readinessImages(t, func(w http.ResponseWriter, _ *http.Request) {
		_, err := w.Write(catalogPNG)
		assert.NoError(t, err)
	})
	base := crud.NewRepository[entity.Card](api.db)
	sources := repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))
	identity := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(base), sources, pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(base), pokemonasia.NewIngester(api.db, api.store, 0), sources)
	outcomes, err := service.NewCardIngestionRunService(identity, nil, images).RepairFirst(t.Context())
	require.NoError(t, err)
	require.NotNil(t, outcomes.CardsWithoutHostedImage)
	assert.Equal(t, 3, *outcomes.CardsWithoutHostedImage)
	assert.Equal(t, 2, outcomes.MissingSourceImages)
	assert.Equal(t, 1, outcomes.InvalidSourceImages)
	assert.Zero(t, outcomes.MissingImages, "new outcomes do not reuse the legacy mixed-unit field")
	assert.Equal(t, "collector-hosted", api.cardRow(t, cards[0].ID).ImageKey)
	run := entity.CatalogRun{State: "success", Step: "host-images", Outcomes: outcomes}
	require.NoError(t, api.db.Create(&run).Error)
	assert.Equal(t, outcomes, catalogView(t, api, c.bearerHeader, run.ID).Selected.Outcomes)
	legacy := entity.CatalogRun{State: "success", Step: "host-images", Outcomes: entity.CatalogIngestionOutcomes{MissingImages: 7}}
	require.NoError(t, api.db.Create(&legacy).Error)
	old := catalogView(t, api, c.bearerHeader, legacy.ID).Selected.Outcomes
	assert.Nil(t, old.CardsWithoutHostedImage)
	assert.Equal(t, 7, old.MissingImages)
}
