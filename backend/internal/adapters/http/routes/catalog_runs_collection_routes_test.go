package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCatalogCollectionReportsPendingAndCompletedResults(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "collection-report"})
	c := api.seedAdminCatalog(t)
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	provider := mocks.NewMockBatchEmbedder(t)
	vector := make([]float32, 1536)
	vector[0] = 1
	release := make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	defer unblock()
	for _, name := range []string{"saved", "pending", "failed", "invalid", "stale"} {
		card := seedCatalogCard(t, api, c, name, "cards/"+name)
		batch := &entity.EmbeddingBatch{JobName: "batches/" + name, Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{card.ID.String(): ""}}
		require.NoError(t, repo.CreateBatch(t.Context(), batch, []uuid.UUID{card.ID}))
		outcome := embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{card.ID.String(): vector}}
		switch name {
		case "pending":
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobRunning, CheckAfter: 10 * time.Millisecond}, nil).Once()
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Run(func(context.Context, string) { <-release }).Return(outcome, nil).Once()
		case "failed":
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobFailed}, nil).Once()
		case "invalid":
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobSucceeded, Failures: map[string]string{card.ID.String(): "invalid vector"}}, nil).Once()
		default:
			if name == "stale" {
				require.NoError(t, api.db.WithContext(t.Context()).Model(&card).Update("image_version", "new-image").Error)
			}
			provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(outcome, nil).Once()
		}
	}
	job := service.NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://fixture-images.test"), api.model)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return &apperr.CatalogPartialError{Err: errors.New("source failed")} }}, catalogrunner.EmbeddingSteps(job)[1]}, "collection-report")
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.Eventually(t, func() bool {
		selected := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected
		return selected.Attempt != nil && selected.Attempt.Status == "waiting-for-provider"
	}, 3*time.Second, 10*time.Millisecond)
	pending := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected
	assert.Equal(t, "active", pending.State)
	assert.Equal(t, "partially-failed", pending.Attempt.Steps[0].Status)
	assert.NotEmpty(t, pending.Attempt.Steps[0].Error)
	collect := pending.Attempt.Steps[4]
	assert.Equal(t, "waiting-for-provider", collect.Status)
	assert.Equal(t, "Check embedding jobs", collect.Operation)
	require.NotEmpty(t, collect.Evidence)
	counts := collectionCounts(t, collect.Evidence)
	assert.Equal(t, int64(3), counts["Completed jobs"])
	assert.Equal(t, int64(1), counts["Jobs observed processing"])
	assert.Equal(t, int64(1), counts["Failed jobs"])
	assert.Equal(t, int64(1), counts["Saved embeddings"])
	assert.Equal(t, int64(1), counts["Awaiting embeddings"])
	assert.Equal(t, int64(1), counts["Invalid embeddings"])
	assert.Equal(t, int64(1), counts["Stale discarded embeddings"])
	assert.NotEmpty(t, collect.Error, "pending jobs must not hide unrelated failures")
	unblock()
	worker.Wait()
	saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected
	assert.Equal(t, "partially-failed", saved.Attempt.Status)
	counts = collectionCounts(t, saved.Attempt.Steps[4].Evidence)
	assert.Equal(t, int64(2), counts["Saved embeddings"])
	pendingCards, err := repo.ListPendingCards(t.Context(), api.model, "catalog", c.set.Code)
	require.NoError(t, err)
	assert.Len(t, pendingCards, 3, "both successfully saved results remain excluded from submission")
}

func TestCatalogCollectionReportsSaveFailureWithoutLosingSavedResults(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "save-report"})
	c := api.seedAdminCatalog(t)
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	provider := mocks.NewMockBatchEmbedder(t)
	vector := make([]float32, 1536)
	vector[0] = 1
	var unsaved uuid.UUID
	for _, name := range []string{"saved", "save-error"} {
		card := seedCatalogCard(t, api, c, name, "cards/"+name)
		batch := &entity.EmbeddingBatch{JobName: "batches/" + name, Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{card.ID.String(): ""}}
		require.NoError(t, repo.CreateBatch(t.Context(), batch, []uuid.UUID{card.ID}))
		call := provider.EXPECT().Collect(mock.Anything, batch.JobName)
		if name == "save-error" {
			unsaved = batch.ID
			call.Run(func(context.Context, string) {
				assert.NoError(t, api.db.Callback().Create().Before("gorm:create").Register("simulated_save_failure", func(db *gorm.DB) {
					if db.Statement.Table == "card_embeddings" {
						db.Error = errors.New("simulated_save_failure")
					}
				}))
			})
		}
		call.Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{card.ID.String(): vector}}, nil).Once()
	}
	defer func() { require.NoError(t, api.db.Callback().Create().Remove("simulated_save_failure")) }()
	job := service.NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://fixture-images.test"), api.model)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }}, catalogrunner.EmbeddingSteps(job)[1]}, "save-report")
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected
	assert.Equal(t, "failed", saved.State)
	counts := collectionCounts(t, saved.Attempt.Steps[4].Evidence)
	assert.Equal(t, int64(2), counts["Completed jobs"])
	assert.Equal(t, int64(1), counts["Saved embeddings"])
	assert.Equal(t, int64(1), counts["Failed-to-save embeddings"])
	batches, err := repo.ListSubmittedBatches(t.Context())
	require.NoError(t, err)
	require.Len(t, batches, 1)
	assert.Equal(t, unsaved, batches[0].ID)
	assert.Empty(t, batches[0].Outcomes, "failed persistence must not leave a successful receipt")
	states, err := repo.CountEmbeddingStates(t.Context(), api.model, "catalog", c.set.Code)
	require.NoError(t, err)
	assert.Equal(t, int64(1), states.Embedded)
	assert.NotContains(t, saved.Error, "simulated_save_failure")
}

func collectionCounts(t *testing.T, evidence []entity.CatalogOperationReport) map[string]int64 {
	t.Helper()
	counts := make(map[string]int64)
	for _, operation := range evidence {
		for _, count := range operation.Counts {
			if count.Name == "Saved embeddings" {
				require.NotNil(t, count.Value, count.Name)
			}
			if count.Value != nil {
				counts[count.Name] += *count.Value
			}
		}
	}
	require.Contains(t, counts, "Saved embeddings")
	return counts
}
