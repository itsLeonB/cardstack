package routes

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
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
	"gorm.io/gorm"
)

func TestGlobalCardMatchReviewsUseCurrentSetEvidenceOnce(t *testing.T) {
	api := catalogTestAPI(t)
	first, second := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	card := entity.Card{ExpansionSetID: first.set.ID, RarityID: first.promoRarity.ID, LocalID: "001", Name: "Accepted Card", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&card).Error)
	moved := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "moved", ExpansionSetID: second.set.ID, Number: "002", Name: "Moved observation", CardID: &card.ID, AcceptedExpansionSetID: &first.set.ID, AcceptedNumber: "001", Reason: "source-identity-changed", Decision: "pending"}
	held := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "held", ExpansionSetID: first.set.ID, Number: "003", Name: "Held observation", Reason: "review-pending", Decision: "pending"}
	moved.Candidates = append(moved.Candidates, entity.CardDuplicateCandidate{CardID: &card.ID, Source: entity.SourcePokemonAsia, Name: card.Name, Number: card.LocalID})
	require.NoError(t, api.db.WithContext(t.Context()).Create(&moved).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Create(&held).Error)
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
	paged := api.Get("/admin/card-match-reviews?expansionSetId="+first.set.ID.String()+"&reason=source-identity-changed&limit=1", first.bearerHeader)
	require.Equal(t, http.StatusOK, paged.Code, paged.Body.String())
	var acceptedSetPage struct {
		Data []dto.CardSourceRecord `json:"data"`
		Meta dto.CardReviewMeta     `json:"meta"`
	}
	require.NoError(t, json.Unmarshal(paged.Body.Bytes(), &acceptedSetPage))
	require.Equal(t, current, acceptedSetPage.Data, "the accepted set retains moved observations with their current-set review context")
	assert.ElementsMatch(t, []dto.CardReviewSetCount{
		{ExpansionSetID: first.set.ID, Pending: 2},
		{ExpansionSetID: second.set.ID, Pending: 1},
	}, acceptedSetPage.Meta.ExpansionSets, "count moved observations once in each eligible set")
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
	require.NoError(t, api.db.WithContext(t.Context()).Create(&cards).Error)
	require.NoError(t, api.db.WithContext(t.Context()).Model(&cards[4]).Update("image_key", "cards/"+cards[4].ID.String()).Error)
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
			require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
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
	require.NoError(t, api.db.WithContext(t.Context()).Create(&run).Error)
	assert.Equal(t, outcomes, catalogView(t, api, c.bearerHeader, run.ID).Selected.Outcomes)
	legacy := entity.CatalogRun{State: "success", Step: "host-images", Outcomes: entity.CatalogIngestionOutcomes{MissingImages: 7}}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&legacy).Error)
	old := catalogView(t, api, c.bearerHeader, legacy.ID).Selected.Outcomes
	assert.Nil(t, old.CardsWithoutHostedImage)
	assert.Equal(t, 7, old.MissingImages)
}

func TestCatalogIngestionCountFailuresTrackAvailability(t *testing.T) {
	for _, sourceFailure := range []bool{false, true} {
		t.Run(map[bool]string{false: "hosted count", true: "source counts"}[sourceFailure], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			records := []entity.CardSourceRecord{
				{ExpansionSetID: c.set.ID, Source: entity.SourcePokemonAsia, UpstreamID: "missing", Number: "001", ImageState: "missing", Reason: "metadata-unavailable"},
				{ExpansionSetID: c.set.ID, Source: entity.SourceTCGCollector, UpstreamID: "invalid", Number: "002", ImageState: "invalid", Reason: "metadata-unavailable"},
			}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
			countFailure := errors.New("count unavailable")
			require.NoError(t, api.db.Callback().Query().After("gorm:query").Register("fail-outcome-count", func(tx *gorm.DB) {
				if (sourceFailure && tx.Statement.Table == "card_source_records") || (!sourceFailure && tx.Statement.Table == "cards" && strings.Contains(tx.Statement.SQL.String(), "count(*)")) {
					tx.Error = countFailure
				}
			}))
			t.Cleanup(func() { require.NoError(t, api.db.Callback().Query().Remove("fail-outcome-count")) })
			base := crud.NewRepository[entity.Card](api.db)
			sources := repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))
			identity := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(base), sources, pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
			images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(base), pokemonasia.NewIngester(api.db, api.store, 0), sources)
			outcomes, err := service.NewCardIngestionRunService(identity, nil, images).RepairFirst(t.Context())
			require.ErrorContains(t, err, countFailure.Error())
			assert.Equal(t, 1, outcomes.Version)
			require.NotNil(t, outcomes.SourceCountsAvailable)
			assert.Equal(t, !sourceFailure, *outcomes.SourceCountsAvailable)
			if sourceFailure {
				require.NotNil(t, outcomes.CardsWithoutHostedImage)
				assert.Zero(t, *outcomes.CardsWithoutHostedImage)
			} else {
				assert.Nil(t, outcomes.CardsWithoutHostedImage)
				assert.Equal(t, 1, outcomes.MissingSourceImages)
				assert.Equal(t, 1, outcomes.InvalidSourceImages)
			}
			run := entity.CatalogRun{State: "failed", Step: "host-images", Outcomes: outcomes}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&run).Error)
			assert.Equal(t, outcomes, catalogView(t, api, c.bearerHeader, run.ID).Selected.Outcomes)
		})
	}
}

func TestGlobalCardMatchReviewSnapshotDuringSourceMove(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		t.Run(fmt.Sprint(reverse), func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			api.seedAdminCatalog(t)
			sets, err := crud.NewRepository[entity.ExpansionSet](api.db).FindAll(t.Context(), crud.Specification[entity.ExpansionSet]{})
			require.NoError(t, err)
			require.Len(t, sets, 2)
			from, to := sets[0].ID, sets[1].ID
			if reverse {
				from, to = to, from
			}
			card := entity.Card{ExpansionSetID: from, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Accepted printing", ImageKey: "hosted-card", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&card).Error)
			record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "moving", ExpansionSetID: from, Number: "002", CardID: &card.ID, AcceptedExpansionSetID: &from, AcceptedNumber: "001", Reason: "source-identity-changed"}
			require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
			before := sourceEvidence(t, api, c.bearerHeader, from)
			require.Len(t, before, 1)
			var moved atomic.Bool
			require.NoError(t, api.db.Callback().Query().After("gorm:query").Register("move-source-during-read", func(tx *gorm.DB) {
				if tx.Statement.Table != "card_source_records" || !moved.CompareAndSwap(false, true) {
					return
				}
				// This commits on another connection while the listing transaction remains open.
				require.NoError(t, api.db.WithContext(t.Context()).Model(&record).Update("expansion_set_id", to).Error)
			}))
			t.Cleanup(func() { require.NoError(t, api.db.Callback().Query().Remove("move-source-during-read")) })
			response := api.Get("/admin/card-source-records", c.bearerHeader)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.True(t, moved.Load())
			var global struct {
				Data []dto.CardSourceRecord `json:"data"`
			}
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &global))
			require.Equal(t, before, global.Data, "one snapshot retains each observation and its accepted Card evidence once")
			var after entity.CardSourceRecord
			require.NoError(t, api.db.WithContext(t.Context()).First(&after, record.ID).Error)
			assert.Equal(t, to, after.ExpansionSetID)
		})
	}
}

func TestCardMatchReviewsPageFiltersAndFullEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	c, other := api.seedAdminCatalog(t), api.seedAdminCatalog(t)
	api.seedAdminCatalog(t) // An empty catalog set must not appear in review availability.
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "005", Name: "Accepted printing", ImageKey: "hosted-image", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&card).Error)
	records := []entity.CardSourceRecord{
		{UpstreamID: "001", Number: "001", Reason: "number-reused-by-source"},
		{UpstreamID: "002", Number: "002", Reason: "review-pending"},
		{UpstreamID: "003", Number: "001", Reason: "number-reused-by-source"},
		{UpstreamID: "004", Number: "004", Decision: "different"},
		{UpstreamID: "005", Number: "005", Decision: "same", Reason: "source-identity-changed", CardID: &card.ID, AcceptedNumber: "005", AcceptedExpansionSetID: &c.set.ID},
		{UpstreamID: "006", Number: "006", Decision: "same", Reason: "card-merge-required"},
		{UpstreamID: "007", Number: "007", Reason: "metadata-unavailable"},
	}
	for i := range records {
		records[i].Source, records[i].ExpansionSetID, records[i].Name = entity.SourcePokemonAsia, c.set.ID, "Observation "+records[i].UpstreamID
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
	elsewhere := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "008", ExpansionSetID: other.set.ID, Number: "008", Reason: "review-pending"}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&elsewhere).Error)
	type page struct {
		Data []dto.CardSourceRecord `json:"data"`
		Meta dto.CardReviewMeta     `json:"meta"`
	}
	read := func(query string) page {
		t.Helper()
		response := api.Get("/admin/card-match-reviews?"+query, c.bearerHeader)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		var out page
		require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
		return out
	}
	var enriched int
	require.NoError(t, api.db.Callback().Query().After("gorm:query").Register("count-full-evidence-reads", func(tx *gorm.DB) {
		if _, rows := tx.Statement.Dest.(*[]entity.CardSourceRecord); rows && tx.Statement.Table == "card_source_records" && len(tx.Statement.Selects) == 0 {
			enriched++
		}
	}))
	first := read("limit=2")
	require.NoError(t, api.db.Callback().Query().Remove("count-full-evidence-reads"))
	assert.Equal(t, 1, enriched, "only sets on the selected page need full evidence")
	require.Len(t, first.Data, 2)
	assert.Equal(t, []uuid.UUID{records[0].ID, records[1].ID}, []uuid.UUID{first.Data[0].ID, first.Data[1].ID})
	assert.Equal(t, 6, first.Meta.Total)
	assert.Equal(t, 6, first.Meta.Pending)
	assert.Equal(t, 2, first.Meta.Saved)
	require.Len(t, first.Meta.ExpansionSets, 2, "include sets outside the current page, not empty catalog sets")
	counts := map[uuid.UUID][2]int{}
	for _, set := range first.Meta.ExpansionSets {
		counts[set.ExpansionSetID] = [2]int{set.Pending, set.Saved}
	}
	assert.Equal(t, map[uuid.UUID][2]int{c.set.ID: {5, 2}, other.set.ID: {1, 0}}, counts)
	assert.Contains(t, first.Meta.Reasons, "card-merge-required", "reasons outside this page remain available")
	require.Len(t, first.Data[0].Candidates, 1)
	require.NotNil(t, first.Data[0].Candidates[0].SourceRecordID)
	assert.Equal(t, records[2].ID, *first.Data[0].Candidates[0].SourceRecordID, "candidate beyond the page remains visible")
	full := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	assert.Equal(t, full[0], first.Data[0], "paged and internal evidence share full-set review versions")
	second := read("limit=2&page=2")
	require.Len(t, second.Data, 2)
	assert.Equal(t, records[2].ID, second.Data[0].ID)
	assert.Equal(t, records[4].ID, second.Data[1].ID)
	filtered := read("limit=1&page=2&expansionSetId=" + c.set.ID.String() + "&reason=number-reused-by-source")
	require.Len(t, filtered.Data, 1)
	assert.Equal(t, records[2].ID, filtered.Data[0].ID)
	assert.Equal(t, 2, filtered.Meta.Total)
	assert.Equal(t, 6, filtered.Meta.PendingAll)
	assert.Equal(t, first.Meta.ExpansionSets, filtered.Meta.ExpansionSets, "set availability ignores the selected set, reason and page")
	saved := read("view=saved&limit=1&page=2&expansionSetId=" + c.set.ID.String())
	require.Len(t, saved.Data, 1)
	assert.Equal(t, first.Meta.ExpansionSets, saved.Meta.ExpansionSets, "both views expose global pending and saved counts")
	assert.Equal(t, records[4].ID, saved.Data[0].ID)
	require.NotNil(t, saved.Data[0].AcceptedCard)
	assert.Equal(t, card.Name, saved.Data[0].AcceptedCard.Name)
	response := api.Post("/admin/card-source-records/"+records[4].ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": saved.Data[0].ReviewVersion, "decision": "reopen"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	afterReopen := read("view=saved&limit=1&page=2&expansionSetId=" + c.set.ID.String())
	assert.Equal(t, 1, afterReopen.Meta.Total)
	assert.Equal(t, 1, afterReopen.Meta.Page)
	// A change outside the page invalidates the full-set receipt.
	response = api.Post("/admin/card-source-records/"+records[0].ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": first.Data[0].ReviewVersion, "decision": "pending"})
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	filtered = read("limit=1&page=2&expansionSetId=" + c.set.ID.String() + "&reason=number-reused-by-source")
	response = api.Post("/admin/card-source-records/"+records[2].ID.String()+"/resolve", c.bearerHeader, map[string]any{"expansionSetId": c.set.ID, "reviewVersion": filtered.Data[0].ReviewVersion, "decision": "different"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	shrunk := read("limit=1&page=2&expansionSetId=" + c.set.ID.String() + "&reason=number-reused-by-source")
	assert.Equal(t, 1, shrunk.Meta.Total)
	assert.Equal(t, 1, shrunk.Meta.Page)
	require.Len(t, shrunk.Data, 1)
	assert.Equal(t, records[0].ID, shrunk.Data[0].ID)
	assert.Equal(t, http.StatusUnprocessableEntity, api.Get("/admin/card-match-reviews?limit=101", c.bearerHeader).Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/card-match-reviews").Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/card-match-reviews", bearer(api.tokenFor(t, "reader@example.com"))).Code)
}
