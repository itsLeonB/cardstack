package routes

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCardMerge_KeepsOnlyCatalogVectorsForTheChosenImage(t *testing.T) {
	for _, sameImage := range []bool{false, true} {
		t.Run(map[bool]string{false: "different images with colliding versions", true: "canonical collision"}[sameImage], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			aKey := "cards/original-asia"
			if sameImage {
				aKey = "cards/chosen"
			}
			require.NoError(t, api.db.Model(&a).Updates(map[string]any{"image_key": aKey, "image_version": "v1"}).Error)
			require.NoError(t, api.db.Model(&b).Updates(map[string]any{"image_key": "cards/chosen", "image_version": "v1", "updated_by": entity.SourceAdmin}).Error)
			rows := []entity.CardEmbedding{
				{CardID: a.ID, Model: api.model, Source: "catalog", ImageVersion: "v1", Embedding: pgvector.NewVector(axisVector(0))},
				{CardID: b.ID, Model: api.model, Source: "catalog", ImageVersion: "v1", Embedding: pgvector.NewVector(axisVector(1))},
				{CardID: b.ID, Model: "older-model", Source: "catalog", ImageVersion: "v1", Embedding: pgvector.NewVector(axisVector(2))},
				{CardID: b.ID, Model: "stale-model", Source: "catalog", ImageVersion: "old-image", Embedding: pgvector.NewVector(axisVector(3))},
				{CardID: b.ID, Model: api.model, Source: "correction:photo", ImageVersion: "private-photo-version", Embedding: pgvector.NewVector(axisVector(4))},
			}
			require.NoError(t, api.db.Create(&rows).Error)
			body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
			preview := previewMerge(t, api, c, body)
			require.Empty(t, preview.BlockedReasons)
			response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			var saved []entity.CardEmbedding
			require.NoError(t, api.db.Where("card_id IN ?", []any{a.ID, b.ID}).Order("model, source").Find(&saved).Error)
			require.Len(t, saved, 3)
			for _, row := range saved {
				assert.Equal(t, a.ID, row.CardID)
				switch row.Model {
				case "older-model":
					assert.Equal(t, rows[2].Embedding, row.Embedding)
				case api.model:
					if row.Source != "catalog" {
						assert.Equal(t, rows[4].Embedding, row.Embedding)
						assert.Equal(t, "private-photo-version", row.ImageVersion)
					} else if sameImage {
						assert.Equal(t, rows[0].Embedding, row.Embedding)
					} else {
						assert.Equal(t, rows[1].Embedding, row.Embedding)
					}
				}
			}
		})
	}
}

func TestCardMerge_WaitsForCollectionThenPreservesCollidingBatchRequests(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	for _, card := range []entity.Card{a, b} {
		require.NoError(t, api.db.Model(&card).Updates(map[string]any{"image_key": "cards/" + card.ID.String(), "image_version": "v1"}).Error)
	}
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	batch := entity.EmbeddingBatch{JobName: "batches/" + uuid.NewString(), Correlation: "original-request", Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted,
		ImageVersions: map[string]string{a.ID.String(): "v1", b.ID.String(): "v1"},
		Manifest:      map[string]entity.EmbeddingBatchImage{a.ID.String(): {Key: "cards/" + a.ID.String(), Version: "v1", Owner: a.UpdatedBy}, b.ID.String(): {Key: "cards/" + b.ID.String(), Version: "v1", Owner: b.UpdatedBy}}}
	require.NoError(t, repo.CreateBatch(t.Context(), &batch, []uuid.UUID{a.ID, b.ID}))
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	blocked := previewMerge(t, api, c, body)
	require.NotEmpty(t, blocked.BlockedReasons)
	// The provider can finish while the result file remains unreadable.
	provider := mocks.NewMockBatchEmbedder(t)
	provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{}, &embedding.CollectionError{Cause: assert.AnError, Permanent: true}).Once()
	job := service.NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://fixture-images.test"), api.model)
	summary, err := job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, summary.Failed)
	blocked = previewMerge(t, api, c, body)
	assert.Contains(t, blocked.BlockedReasons, "Paid embedding work is unfinished or unresolved")
	response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, blocked))
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{a.ID.String(): axisVector(0), b.ID.String(): axisVector(1)}}, nil).Once()
	summary, err = job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, summary.Embedded)
	var before entity.EmbeddingBatch
	require.NoError(t, api.db.First(&before, "id = ?", batch.ID).Error)
	// A committed result receipt alone is not the final application checkpoint.
	require.NoError(t, api.db.Model(&before).Update("state", "submitted").Error)
	assert.NotEmpty(t, previewMerge(t, api, c, body).BlockedReasons)
	summary, err = job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, summary.Collected, "receipt recovery must not read the provider again")
	require.NoError(t, api.db.First(&before, "id = ?", batch.ID).Error)
	preview := previewMerge(t, api, c, body)
	require.Empty(t, preview.BlockedReasons)
	response = api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var after entity.EmbeddingBatch
	require.NoError(t, api.db.First(&after, "id = ?", batch.ID).Error)
	assert.Equal(t, before, after, "provider IDs, request/image keys and result receipts are immutable")
	ids, err := repo.ListBatchCardIDs(t.Context(), batch.ID)
	require.NoError(t, err)
	assert.ElementsMatch(t, []uuid.UUID{a.ID, b.ID}, ids, "later result lookup uses original request IDs")
	var links []entity.EmbeddingBatchCard
	require.NoError(t, api.db.Where("batch_id = ?", batch.ID).Find(&links).Error)
	require.Len(t, links, 2, "both original images keep their associations")
	for _, link := range links {
		assert.Equal(t, a.ID, link.CardID)
		assert.Equal(t, "v1", link.ImageVersion)
	}
	// Completed history must not cause a new provider read.
	summary, err = job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Zero(t, summary.Collected)
	assert.WithinDuration(t, time.Now(), *after.CollectedAt, time.Minute)
}

func TestCardMerge_UnknownAcceptanceDefersOnlyItsPair(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	require.NoError(t, api.db.Model(&b).Update("image_key", "cards/unknown").Error)
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	provider := mocks.NewMockBatchEmbedder(t)
	images := mocks.NewMockImageFetcher(t)
	images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/unknown").Return("image/png", catalogPNG, nil).Once()
	provider.EXPECT().Prepare(mock.Anything, mock.Anything).Return("files/original-input", nil).Once()
	provider.EXPECT().Submit(mock.Anything, mock.Anything).Return("", assert.AnError).Once()
	job := service.NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://fixture-images.test"), api.model)
	_, err := job.SubmitCatalog(t.Context(), dto.SubmitCatalogRequest{Set: c.set.Code})
	require.Error(t, err)
	var before entity.EmbeddingBatch
	require.NoError(t, api.db.Where("state = 'uncertain'").First(&before).Error)
	body := map[string]any{"card_a_id": a.ID, "card_b_id": b.ID}
	preview := previewMerge(t, api, c, body)
	assert.Contains(t, preview.BlockedReasons, "Paid embedding work is unfinished or unresolved")
	response := api.Post("/admin/cards/merge/confirm", c.bearerHeader, mergeConfirmation(body, preview))
	require.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	other := api.seedAdminCatalog(t)
	x, y := mergePair(t, api, other)
	otherBody := map[string]any{"card_a_id": x.ID, "card_b_id": y.ID}
	eligible := previewMerge(t, api, other, otherBody)
	require.Empty(t, eligible.BlockedReasons)
	response = api.Post("/admin/cards/merge/confirm", other.bearerHeader, mergeConfirmation(otherBody, eligible))
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var after entity.EmbeddingBatch
	require.NoError(t, api.db.First(&after, "id = ?", before.ID).Error)
	assert.Equal(t, before, after, "neither preview nor merge may release or resubmit unknown work")
}
