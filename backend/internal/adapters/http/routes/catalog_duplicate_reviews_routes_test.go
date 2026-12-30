package routes

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/mock"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestCatalogDuplicateReviewRetainsReusedNumberEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "Champion", Category: "Trainer", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.Create(&card).Error)
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	incoming := card
	incoming.ID = uuid.Nil
	incoming.Name = "Top 4"
	result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: incoming, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "top4", Number: "M-P", ReferenceURL: "javascript:alert(1)", ReusedNumber: true}})
	require.NoError(t, err)
	assert.Equal(t, "held", result.State)
	assert.True(t, result.Card.IsZero())
	response := api.Get("/admin/card-source-records?expansionSetId="+c.set.ID.String(), c.bearerHeader)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var out struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	require.Len(t, out.Data, 1)
	assert.Equal(t, "Top 4", out.Data[0]["name"])
	assert.Empty(t, out.Data[0]["referenceUrl"])
	candidates, ok := out.Data[0]["candidates"].([]any)
	require.True(t, ok, "review must expose saved candidate evidence")
	require.Len(t, candidates, 1)
	assert.Equal(t, card.ID.String(), candidates[0].(map[string]any)["cardId"])
	assert.Equal(t, "number-reused-by-source", candidates[0].(map[string]any)["reason"])
}

func TestCatalogDuplicateReviewShowsUnlinkedReusedNumberCandidates(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	for _, id := range []string{"19848", "19849"} {
		result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "Simbol Kemenangan", SourceImageURL: "https://asia.pokemon-card.com/id/card-img/id000" + id + ".png"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: id, Number: "M-P", ReusedNumber: true}})
		require.NoError(t, err)
		assert.Equal(t, "held", result.State)
		assert.True(t, result.Card.IsZero())
	}
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 2)
	for i, record := range records {
		assert.Nil(t, record.CardID)
		require.Len(t, record.Candidates, 1)
		candidate := record.Candidates[0]
		assert.Nil(t, candidate.CardID)
		require.NotNil(t, candidate.SourceRecordID)
		assert.Equal(t, records[1-i].ID, *candidate.SourceRecordID)
		assert.Equal(t, records[1-i].UpstreamID, candidate.UpstreamID)
		assert.Equal(t, "M-P", candidate.Number)
		assert.NotEmpty(t, candidate.ImageURL)
	}
}

func TestCatalogDuplicateReviewMissingImagesHoldWithoutBlockingOtherRecords(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First", Category: "Trainer"}
	saved, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "first", Number: "001"}})
	require.NoError(t, err)
	require.Equal(t, "success", saved.State)
	card.LocalID, card.Name = "002", "Different name"
	held, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "missing", Number: "002"}})
	require.NoError(t, err)
	assert.Equal(t, "held", held.State)
	assert.Equal(t, "comparison-image-unavailable", held.Reason)
	assert.True(t, held.Card.IsZero())
	card.LocalID = "003"
	later, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "later", Number: "003"}})
	require.NoError(t, err)
	assert.Equal(t, "success", later.State)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 3)
	var unlinked int
	for _, record := range records {
		if record.CardID == nil {
			unlinked++
			assert.Equal(t, "unfinished", record.Work)
		}
	}
	assert.Equal(t, 1, unlinked)
}

// These generated images test ingestion mechanics, not visual calibration.
func reviewPNG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 24, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 24; x++ {
			img.Set(x, y, color.NRGBA{R: shade, G: uint8(x * 5), B: uint8(y * 5), A: 255})
		}
	}
	var out bytes.Buffer
	require.NoError(t, png.Encode(&out, img))
	return out.Bytes()
}

func TestCatalogDuplicateReviewComparesLocallyWithoutRefetchingFinalImages(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	body := reviewPNG(t, 20)
	incomingBody := append(append([]byte(nil), body...), 0)
	requests := map[string]int{}
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		requests[r.URL.Path]++
		response := body
		if r.URL.Path == "/incoming.png" {
			response = incomingBody
		}
		_, err := w.Write(response)
		assert.NoError(t, err)
	})
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Energi Dasar Kegelapan", Category: "Energi", SourceImageURL: "https://asia.pokemon-card.com/final.png"}
	first, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-dark", Number: "DAR"}})
	require.NoError(t, err)
	require.Equal(t, "success", first.State)
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Once()
	_, err = service.NewCardImageService(crud.NewTransactor(api.db), crud.NewRepository[entity.Card](api.db), pokemonasia.NewIngester(api.db, api.store, 0), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))).Refresh(t.Context(), dto.CardImageRefresh{CardID: first.Card.ID})
	require.NoError(t, err)
	require.True(t, sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0].Final)
	baseline := sourceEvidence(t, api, c.bearerHeader, c.set.ID)[0].ValidatedImageVersion
	vector := make([]float32, 1536)
	vector[0] = 1
	// Different saved models must fall back to local evidence, not compare vectors.
	for _, saved := range []entity.CardEmbedding{{CardID: first.Card.ID, Model: "model-a", Source: "catalog", ImageVersion: baseline, Embedding: pgvector.NewVector(vector)}, {CardID: first.Card.ID, Model: "model-b", Source: "catalog", ImageVersion: fmt.Sprintf("%x", sha256.Sum256(incomingBody)), Embedding: pgvector.NewVector(vector)}} {
		require.NoError(t, api.db.Create(&saved).Error)
	}
	card.LocalID, card.Name, card.SourceImageURL = "100", "Darkness Energy", "https://static.tcgcollector.com/incoming.png"
	request := dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "collector-dark", Number: "100"}}
	for range 2 {
		held, err := ingestion.Save(t.Context(), request)
		require.NoError(t, err)
		assert.Equal(t, "held", held.State)
		assert.Equal(t, "likely-duplicate", held.Reason)
		assert.True(t, held.Card.IsZero())
		records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
		require.Len(t, records, 2)
		require.Len(t, records[1].Candidates, 1)
		candidate := records[1].Candidates[0]
		require.NotNil(t, candidate.CardID)
		assert.Equal(t, first.Card.ID, *candidate.CardID)
		assert.Equal(t, "DAR", candidate.Number)
		assert.Equal(t, "similar-image", candidate.Reason)
		assert.Equal(t, "rgb-12x18-v1", candidate.Method)
		assert.NotEmpty(t, candidate.ImageVersion)
		assert.NotEqual(t, candidate.ImageVersion, candidate.ComparedImageVersion)
		assert.Equal(t, "review", records[1].Work)
		assert.True(t, records[0].Final)
	}
	assert.Equal(t, map[string]int{"/final.png": 1, "/incoming.png": 1}, requests)
}

func TestCatalogDuplicateReviewBuildsLegacyFinalEvidenceFromHostedImage(t *testing.T) {
	for _, tc := range []struct {
		name, image, state, reason string
		wrongHostedVersion         bool
	}{
		{"duplicate", "darkness-collector.png", "held", "likely-duplicate", false},
		{"distinct", "fire-collector.png", "success", "", false},
		{"wrong hosted version", "darkness-collector.png", "held", "comparison-image-failed", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			hosted, err := os.ReadFile("testdata/duplicate-reviews/darkness-asia.png")
			require.NoError(t, err)
			incoming, err := os.ReadFile("testdata/duplicate-reviews/" + tc.image)
			require.NoError(t, err)
			version := fmt.Sprintf("%x", sha256.Sum256(hosted))
			card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Energi Dasar Kegelapan", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, SourceImageURL: "https://asia.pokemon-card.com/final.png", ImageKey: "cards/legacy/" + version, ImageVersion: version}
			require.NoError(t, api.db.Create(&card).Error)
			source := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "legacy-final", ExpansionSetID: c.set.ID, Number: "DAR", Name: card.Name, CardID: &card.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "DAR", ImageURL: card.SourceImageURL, ImageState: "hosted", ValidatedImageVersion: version, HostedImageVersion: version, HostedImageKey: card.ImageKey}
			require.NoError(t, api.db.Create(&source).Error)
			if tc.wrongHostedVersion {
				api.store.EXPECT().Get(mock.Anything, card.ImageKey).Return(append(append([]byte(nil), hosted...), 0), nil).Twice()
			} else {
				api.store.EXPECT().Get(mock.Anything, card.ImageKey).Return(hosted, nil).Once()
			}
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				assert.NotEqual(t, "/final.png", r.URL.Path, "Final source image must not be downloaded")
				_, writeErr := w.Write(incoming)
				assert.NoError(t, writeErr)
			})
			ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
			for _, number := range []string{"100", "101"} {
				result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: number, Name: "Collector energy", SourceImageURL: "https://static.tcgcollector.com/" + number + ".png"}, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "legacy-compare-" + number, Number: number}})
				require.NoError(t, err)
				assert.Equal(t, tc.state, result.State)
				assert.Equal(t, tc.reason, result.Reason)
			}
			records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
			require.Len(t, records, 3)
			assert.True(t, records[0].Final)
		})
	}
}

func TestCatalogDuplicateReviewNamesAloneDoNotCreateCandidates(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	existingBody, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", "grass-asia.png"))
	require.NoError(t, err)
	incomingBody, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", "fire-collector.png"))
	require.NoError(t, err)
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		body := existingBody
		if r.URL.Path == "/different.png" {
			body = incomingBody
		}
		_, err := w.Write(body)
		assert.NoError(t, err)
	})
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "GRA", Name: "Same name", Category: "Trainer", SourceImageURL: "https://asia.pokemon-card.com/first.png"}
	_, err = ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "first", Number: "GRA"}})
	require.NoError(t, err)
	card.LocalID, card.SourceImageURL = "095", "https://static.tcgcollector.com/different.png"
	result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "other", Number: "095"}})
	require.NoError(t, err)
	assert.Equal(t, "success", result.State)
	assert.False(t, result.Card.IsZero())
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 2)
	assert.Empty(t, records[1].Candidates)
	assert.Equal(t, "hosting-only", records[1].Work)
}

func TestCatalogDuplicateReviewOperatorConfirmedImages(t *testing.T) {
	for _, expansion := range []struct {
		name, prefix string
		start        int
	}{{"S10b", "", 94}, {"S8a", "s8a-", 31}} {
		for index, energy := range []struct{ name, code string }{{"grass", "GRA"}, {"fire", "FIR"}, {"water", "WAT"}, {"lightning", "LIG"}, {"psychic", "PSY"}, {"fighting", "FIG"}, {"darkness", "DAR"}, {"metal", "MET"}} {
			t.Run(expansion.name+"/"+energy.name, func(t *testing.T) {
				api := catalogTestAPI(t)
				c := api.seedAdminCatalog(t)
				bodies := map[string][]byte{}
				for _, side := range []string{"asia", "collector"} {
					body, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", expansion.prefix+energy.name+"-"+side+".png"))
					require.NoError(t, err)
					bodies["/"+side+".png"] = body
				}
				readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
					_, err := w.Write(bodies[r.URL.Path])
					assert.NoError(t, err)
				})
				ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
				card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: energy.code, Name: energy.name, Category: "Energi", SourceImageURL: "https://asia.pokemon-card.com/asia.png"}
				first, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia", Number: energy.code}})
				require.NoError(t, err)
				require.Equal(t, "success", first.State)
				card.LocalID, card.SourceImageURL = fmt.Sprintf("%03d", expansion.start+index), "https://static.tcgcollector.com/collector.png"
				held, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "collector", Number: card.LocalID}})
				require.NoError(t, err)
				require.Equal(t, "likely-duplicate", held.Reason)
				require.True(t, held.Card.IsZero())
				records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
				require.Len(t, records, 2)
				require.Len(t, records[1].Candidates, 1)
				candidate := records[1].Candidates[0]
				require.NotNil(t, candidate.Similarity)
				t.Logf("%s %s %s/%s similarity %.6f", expansion.name, energy.name, energy.code, card.LocalID, *candidate.Similarity)
				assert.Equal(t, first.Card.ID, *candidate.CardID)
			})
		}
	}
}

func TestCatalogDuplicateReviewFailedImagesRemainRetryable(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	body := reviewPNG(t, 40)
	status := http.StatusNotFound
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/incoming.png" && status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, err := w.Write(body)
		assert.NoError(t, err)
	})
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First", Category: "Trainer", SourceImageURL: "https://asia.pokemon-card.com/existing.png"}
	_, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "first", Number: "001"}})
	require.NoError(t, err)
	card.LocalID, card.SourceImageURL = "002", "https://static.tcgcollector.com/incoming.png"
	request := dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "incoming", Number: "002"}}
	for _, tc := range []struct {
		status       int
		reason, work string
	}{{http.StatusNotFound, "comparison-image-unavailable", "unfinished"}, {http.StatusServiceUnavailable, "comparison-image-failed", "unfinished"}, {http.StatusOK, "likely-duplicate", "review"}} {
		status = tc.status
		result, err := ingestion.Save(t.Context(), request)
		require.NoError(t, err)
		assert.Equal(t, tc.reason, result.Reason)
		assert.True(t, result.Card.IsZero())
		records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
		require.Len(t, records, 2)
		assert.Equal(t, tc.work, records[1].Work)
	}
}

func TestCatalogDuplicateReviewReusesSavedImageVectorsWithoutDownloads(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	existing := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Energy", Category: "Energi", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, ImageKey: "cards/old/final", ImageVersion: "image-v1"}
	require.NoError(t, api.db.Create(&existing).Error)
	first := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "first", ExpansionSetID: c.set.ID, Number: "DAR", CardID: &existing.ID, AcceptedNumber: "DAR", AcceptedExpansionSetID: &c.set.ID, ImageURL: "https://asia.pokemon-card.com/final.png", ImageState: "hosted", ValidatedImageVersion: "image-v1", HostedImageVersion: "image-v1", HostedImageKey: existing.ImageKey}
	incoming := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "incoming", ExpansionSetID: c.set.ID, Number: "100", ImageURL: "https://static.tcgcollector.com/incoming.png", ImageState: "validated", ValidatedImageVersion: "image-v1"}
	require.NoError(t, api.db.Create(&first).Error)
	require.NoError(t, api.db.Create(&incoming).Error)
	vector := make([]float32, 1536)
	vector[0] = 1
	require.NoError(t, api.db.Create(&entity.CardEmbedding{CardID: existing.ID, Model: "saved-model", Source: "catalog", ImageVersion: "image-v1", Embedding: pgvector.NewVector(vector)}).Error)
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("saved current vectors must not download", r.URL)
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "100", Name: "Collector energy", Category: "Energi", SourceImageURL: incoming.ImageURL}
	result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "incoming", Number: "100"}})
	require.NoError(t, err)
	assert.Equal(t, "likely-duplicate", result.Reason)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records[1].Candidates, 1)
	assert.Equal(t, "saved-embedding", records[1].Candidates[0].Method)
}

func TestCatalogDuplicateReviewCachesIncomingVectorsByVersion(t *testing.T) {
	for _, scenario := range []struct {
		name           string
		incomingModel  string
		otherModel     string
		refreshVersion bool
		method         string
		candidates     int
	}{
		{"saved vectors", "model-a", "model-a", false, "saved-embedding", 2},
		{"no incoming vectors", "", "", false, "rgb-12x18-v1", 2},
		{"different models", "model-a", "model-b", false, "rgb-12x18-v1", 2},
		{"version changes during fallback", "", "model-a", true, "saved-embedding", 1},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			local := make(datatypes.JSONSlice[float32], 12*18*3)
			for i := range local {
				local[i] = 0.5
			}
			for i := range 2 {
				card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: fmt.Sprintf("%03d", i+1), Name: "Existing", Category: "Energi", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, ImageVersion: "candidate-v1"}
				require.NoError(t, api.db.Create(&card).Error)
				source := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: card.LocalID, ExpansionSetID: c.set.ID, Number: card.LocalID, CardID: &card.ID, AcceptedNumber: card.LocalID, AcceptedExpansionSetID: &c.set.ID, ImageState: "validated", ValidatedImageVersion: "candidate-v1", LocalImageVersion: "rgb-12x18-v1:candidate-v1", LocalImageEvidence: local}
				require.NoError(t, api.db.Create(&source).Error)
			}
			incoming := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "incoming", ExpansionSetID: c.set.ID, Number: "100", ImageURL: "https://static.tcgcollector.com/incoming.png", ImageState: "validated", ValidatedImageVersion: "incoming-v1", LocalImageVersion: "rgb-12x18-v1:incoming-v1", LocalImageEvidence: local}
			if scenario.refreshVersion {
				incoming.LocalImageVersion, incoming.LocalImageEvidence = "", nil
			}
			require.NoError(t, api.db.Create(&incoming).Error)
			body := reviewPNG(t, 20)
			var downloads atomic.Int32
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				downloads.Add(1)
				assert.Equal(t, "/incoming.png", r.URL.Path)
				_, err := w.Write(body)
				assert.NoError(t, err)
			})
			embeddings := mocks.NewMockRepository[entity.CardEmbedding](t)
			vector := make([]float32, 1536)
			vector[0] = 1
			var incomingVectors []entity.CardEmbedding
			if scenario.incomingModel != "" {
				incomingVectors = []entity.CardEmbedding{{Model: scenario.incomingModel, Source: "catalog", ImageVersion: incoming.ValidatedImageVersion, Embedding: pgvector.NewVector(vector)}}
			}
			embeddings.EXPECT().FindAll(mock.Anything, crud.Specification[entity.CardEmbedding]{Model: entity.CardEmbedding{Source: "catalog", ImageVersion: incoming.ValidatedImageVersion}}).Return(incomingVectors, nil).Once()
			if scenario.refreshVersion {
				version := fmt.Sprintf("%x", sha256.Sum256(body))
				embeddings.EXPECT().FindAll(mock.Anything, crud.Specification[entity.CardEmbedding]{Model: entity.CardEmbedding{Source: "catalog", ImageVersion: version}}).Return([]entity.CardEmbedding{{Model: scenario.otherModel, Source: "catalog", ImageVersion: version, Embedding: pgvector.NewVector(vector)}}, nil).Once()
			}
			if scenario.otherModel != "" {
				reads := 2
				if scenario.refreshVersion {
					reads = 1
				}
				embeddings.EXPECT().FindAll(mock.Anything, crud.Specification[entity.CardEmbedding]{Model: entity.CardEmbedding{Source: "catalog", ImageVersion: "candidate-v1"}}).Return([]entity.CardEmbedding{{Model: scenario.otherModel, Source: "catalog", ImageVersion: "candidate-v1", Embedding: pgvector.NewVector(vector)}}, nil).Times(reads)
			}
			ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), embeddings, api.store, mapper.ImageHost{})
			card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: incoming.Number, Name: "Incoming", Category: "Energi", SourceImageURL: incoming.ImageURL}
			result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: incoming.Source, UpstreamID: incoming.UpstreamID, Number: incoming.Number}})
			require.NoError(t, err)
			assert.Equal(t, "held", result.State)
			assert.Equal(t, "likely-duplicate", result.Reason)
			require.NoError(t, api.db.First(&incoming, "id = ?", incoming.ID).Error)
			require.Len(t, incoming.Candidates, scenario.candidates)
			for _, candidate := range incoming.Candidates {
				assert.Equal(t, scenario.method, candidate.Method)
				assert.Equal(t, "similar-image", candidate.Reason)
				assert.Equal(t, "candidate-v1", candidate.ComparedImageVersion)
				require.NotNil(t, candidate.Similarity)
				assert.InDelta(t, 1, *candidate.Similarity, 0.00001)
			}
			if scenario.refreshVersion {
				assert.Equal(t, int32(1), downloads.Load())
				assert.Equal(t, fmt.Sprintf("%x", sha256.Sum256(body)), incoming.ValidatedImageVersion)
				assert.Equal(t, incoming.ValidatedImageVersion, incoming.Candidates[0].ImageVersion)
			} else {
				assert.Zero(t, downloads.Load())
			}
		})
	}
}

func TestCatalogDuplicateReviewDistinctRealPromoDesignsNeverAutoLink(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	championBody, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", "promo-19848.png"))
	require.NoError(t, err)
	finalistBody, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", "promo-19849.png"))
	require.NoError(t, err)
	top4Body, err := os.ReadFile(filepath.Join("testdata", "duplicate-reviews", "promo-19850.png"))
	require.NoError(t, err)
	bodies := map[string][]byte{"/champion.png": championBody, "/finalist.png": finalistBody, "/top4.png": top4Body}
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		_, err := w.Write(bodies[r.URL.Path])
		assert.NoError(t, err)
	})
	champion := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "M-P", Name: "Simbol Kemenangan", Category: "Trainer", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, SourceImageURL: "https://asia.pokemon-card.com/champion.png"}
	require.NoError(t, api.db.Create(&champion).Error)
	source := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "19848", ExpansionSetID: c.set.ID, Number: "M-P", Name: champion.Name, CardID: &champion.ID, AcceptedNumber: "M-P", AcceptedExpansionSetID: &c.set.ID, ImageURL: champion.SourceImageURL, Candidates: datatypes.NewJSONSlice([]entity.CardDuplicateCandidate{})}
	require.NoError(t, api.db.Create(&source).Error)
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	for _, design := range []struct{ id, path string }{{"19849", "finalist"}, {"19850", "top4"}} {
		card := champion
		card.ID = uuid.Nil
		card.SourceImageURL = "https://asia.pokemon-card.com/" + design.path + ".png"
		result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: design.id, Number: "M-P", ReusedNumber: true}})
		require.NoError(t, err)
		assert.Equal(t, "number-reused-by-source", result.Reason)
		assert.True(t, result.Card.IsZero())
	}
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 3)
	for _, record := range records {
		if record.UpstreamID != "19848" {
			assert.Nil(t, record.CardID)
			require.Len(t, record.Candidates, 2)
			championIndex := -1
			for i, candidate := range record.Candidates {
				if candidate.CardID != nil && *candidate.CardID == champion.ID {
					championIndex = i
				}
			}
			require.NotEqual(t, -1, championIndex)
			require.NotNil(t, record.Candidates[championIndex].Similarity)
			assert.Nil(t, record.Candidates[1-championIndex].CardID)
			assert.NotNil(t, record.Candidates[1-championIndex].SourceRecordID)
			t.Logf("distinct M-P %s compared with Champion similarity %.6f; held", record.UpstreamID, *record.Candidates[championIndex].Similarity)
		}
	}
}

func TestCatalogDuplicateReviewPreservesHostingCompletedDuringComparison(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	body := reviewPNG(t, 40)
	entered, release := make(chan struct{}), make(chan struct{})
	var existingRequests atomic.Int32
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/existing.png" && existingRequests.Add(1) == 1 {
			close(entered)
			<-release
		}
		_, err := w.Write(body)
		assert.NoError(t, err)
	})
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "First", Category: "Energi", SourceImageURL: "https://asia.pokemon-card.com/existing.png"}
	first, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "first", Number: "DAR"}})
	require.NoError(t, err)
	card.LocalID, card.SourceImageURL = "100", "https://static.tcgcollector.com/incoming.png"
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		result, err := ingestion.Save(ctx, dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "incoming", Number: "100"}})
		if err == nil && result.State != "held" {
			err = fmt.Errorf("expected held, got %s", result.State)
		}
		done <- err
	}()
	select {
	case <-entered:
	case <-ctx.Done():
		close(release)
		require.NoError(t, ctx.Err())
		return
	}
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Once()
	_, hostErr := service.NewCardImageService(crud.NewTransactor(api.db), crud.NewRepository[entity.Card](api.db), pokemonasia.NewIngester(api.db, api.store, 0), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))).Refresh(ctx, dto.CardImageRefresh{CardID: first.Card.ID})
	close(release)
	require.NoError(t, hostErr)
	require.NoError(t, <-done)
	records := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, records, 2)
	assert.True(t, records[0].Final, "comparison must preserve newer hosting proof")
	assert.Nil(t, records[1].CardID)
}
