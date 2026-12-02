package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogChangedPreparedBatchRequiresRestart(t *testing.T) {
	for _, change := range []string{"edit", "delete"} {
		t.Run(change, func(t *testing.T) {
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				handler.ServeHTTP(w, r)
			}))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "stale-fixture"})
			c := api.seedAdminCatalog(t)
			good := seedCatalogCard(t, api, c, "unchanged", "cards/unchanged")
			changed := seedCatalogCard(t, api, c, "changed", "cards/changed")
			repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
			provider := mocks.NewMockBatchEmbedder(t)
			images := mocks.NewMockImageFetcher(t)
			images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/unchanged").Return("image/png", catalogPNG, nil).Twice()
			images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/changed").Return("image/png", catalogPNG, nil).Once()
			provider.EXPECT().Prepare(mock.Anything, mock.MatchedBy(func(images []embedding.Image) bool { return len(images) == 2 })).RunAndReturn(func(context.Context, []embedding.Image) (string, error) {
				if change == "delete" {
					assert.NoError(t, api.db.Delete(&changed).Error)
				} else {
					assert.NoError(t, api.db.Model(&changed).Updates(map[string]any{"image_key": "cards/admin-edit", "image_version": "admin-version", "updated_by": entity.SourceAdmin}).Error)
				}
				return "files/stale-input", nil
			}).Once()
			job := service.NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://fixture-images.test"), api.model)
			runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
			worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{
				{Name: "ingest-asia", Run: func(context.Context) error { return nil }},
				{Name: "submit-embeddings", Run: func(ctx context.Context) error {
					_, err := job.SubmitCatalog(ctx, dto.SubmitCatalogRequest{Set: c.set.Code})
					return err
				}},
			}, "stale-fixture")
			handler = worker.Handler()
			admission := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
			require.True(t, admission.Admitted)
			worker.Wait()
			failed := catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected
			require.Equal(t, "failed", failed.State, "one stale Card must not silently discard unchanged Cards")
			assert.Contains(t, failed.Error, "Restart")
			provider.AssertNotCalled(t, "Submit", mock.Anything, mock.Anything)
			var intents int64
			require.NoError(t, api.db.Model(&entity.EmbeddingBatch{}).Count(&intents).Error)
			assert.Zero(t, intents, "a rejected claim must not block the remaining work")

			eligible := 1
			if change == "edit" {
				eligible++
				images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/admin-edit").Return("image/png", catalogPNG, nil).Once()
			}
			provider.EXPECT().Prepare(mock.Anything, mock.MatchedBy(func(images []embedding.Image) bool {
				return len(images) == eligible
			})).Return("files/current-input", nil).Once()
			provider.EXPECT().Submit(mock.Anything, mock.MatchedBy(func(input embedding.Submission) bool {
				return input.InputName == "files/current-input"
			})).Return("batches/current", nil).Once()
			restart := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs/"+admission.Run.ID.String()+"/retry")
			require.True(t, restart.Admitted)
			worker.Wait()
			assert.Equal(t, "success", catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected.State)
			batches, err := repo.ListSubmittedBatches(t.Context())
			require.NoError(t, err)
			require.Len(t, batches, 1)
			ids, err := repo.ListBatchCardIDs(t.Context(), batches[0].ID)
			require.NoError(t, err)
			assert.Len(t, ids, eligible)
			assert.Contains(t, ids, good.ID, "Restart must include the unchanged Card from the rejected batch")
			if change == "edit" {
				assert.Equal(t, "admin-version", batches[0].ImageVersions[changed.ID.String()])
			}
		})
	}
}

func TestCatalogCollectionSurvivesRepeatedManualRetries(t *testing.T) {
	for _, rateLimited := range []bool{false, true} {
		t.Run(map[bool]string{false: "read failure", true: "quota failure"}[rateLimited], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			card := seedCatalogCard(t, api, c, "known-job", "cards/known-job")
			repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
			batch := &entity.EmbeddingBatch{JobName: "batches/recoverable", Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{card.ID.String(): ""}}
			require.NoError(t, repo.CreateBatch(t.Context(), batch, []uuid.UUID{card.ID}))
			provider := mocks.NewMockBatchEmbedder(t)
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{}, &embedding.CollectionError{Cause: errors.New("temporary provider read failure")}).Times(5)
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{}, &embedding.CollectionError{Cause: errors.New("sixth provider read failure"), RateLimited: rateLimited, RetryAfter: 2 * time.Minute}).Once()
			job := service.NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://fixture-images.test"), api.model)
			for attempt := 1; attempt <= 6; attempt++ {
				before := time.Now()
				summary, err := job.CollectBatches(t.Context())
				require.NoError(t, err, "read failure %d must not violate the saved retry budget", attempt)
				assert.Equal(t, 1, summary.Failed)
				var saved entity.EmbeddingBatch
				require.NoError(t, api.db.First(&saved, "id = ?", batch.ID).Error)
				assert.Equal(t, min(attempt, 5), saved.CollectionAttempts)
				assert.Equal(t, entity.EmbeddingBatchSubmitted, saved.State)
				assert.Equal(t, batch.JobName, saved.JobName)
				assert.Contains(t, saved.CollectionError, "known job still blocks")
				if attempt == 6 {
					if rateLimited {
						require.NotNil(t, saved.NextCheckAt, "manual retry must still respect provider quota wait")
						assert.True(t, saved.NextCheckAt.After(before.Add(2*time.Minute)))
						assert.NotNil(t, summary.ProviderRetryAt)
						waiting, err := job.CollectBatches(t.Context())
						require.NoError(t, err)
						assert.Equal(t, 1, waiting.Running)
					} else {
						assert.Nil(t, saved.NextCheckAt, "an exhausted read budget needs an explicit retry")
					}
				}
				pending, err := job.SubmitCatalog(t.Context(), dto.SubmitCatalogRequest{Set: c.set.Code})
				require.NoError(t, err)
				assert.EqualValues(t, 1, pending.InFlight, "unreadable known jobs must not cause another paid create")
				// Advance only the saved fixture deadline before the next explicit retry.
				require.NoError(t, api.db.Model(batch).Update("next_check_at", time.Now().Add(-time.Second)).Error)
			}
			vector := make([]float32, embedding.Dimensions)
			vector[0] = 1
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{card.ID.String(): vector}}, nil).Once()
			summary, err := job.CollectBatches(t.Context())
			require.NoError(t, err)
			assert.Equal(t, 1, summary.Embedded)
			assert.Zero(t, summary.Failed)
			var saved entity.EmbeddingBatch
			require.NoError(t, api.db.First(&saved, "id = ?", batch.ID).Error)
			assert.Empty(t, saved.CollectionError)
			assert.Equal(t, "success", saved.Outcomes[card.ID.String()])
			pending, err := job.SubmitCatalog(t.Context(), dto.SubmitCatalogRequest{Set: c.set.Code})
			require.NoError(t, err)
			assert.EqualValues(t, 1, pending.AlreadyEmbedded)
			assert.Zero(t, pending.Submitted)
		})
	}
}
