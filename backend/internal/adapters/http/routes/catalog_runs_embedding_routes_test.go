package routes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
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

func TestCatalogExplicitSubmissionRetryReusesKnownJobs(t *testing.T) {
	var handler http.Handler
	requests := make(chan *http.Request, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- r.Clone(context.Background())
		handler.ServeHTTP(w, r)
	}))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "paid-fixture"})
	c := api.seedAdminCatalog(t)
	known := seedCatalogCard(t, api, c, "known", "cards/known")
	unknown := seedCatalogCard(t, api, c, "unknown", "cards/unknown")
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	batch := &entity.EmbeddingBatch{JobName: "batches/known", Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{known.ID.String(): ""}}
	require.NoError(t, repo.CreateBatch(t.Context(), batch, []uuid.UUID{known.ID}))
	provider := mocks.NewMockBatchEmbedder(t)
	images := mocks.NewMockImageFetcher(t)
	images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/unknown").Return("image/png", catalogPNG, nil).Times(3)
	provider.EXPECT().Prepare(mock.Anything, mock.MatchedBy(func(images []embedding.Image) bool { return len(images) == 1 && images[0].Key == unknown.ID.String() })).Return("files/input", nil).Once()
	var paidCreates atomic.Int32
	provider.EXPECT().Submit(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, embedding.Submission) (string, error) {
		if paidCreates.Add(1) == 1 {
			return "", errors.New("private upstream body")
		}
		return "batches/retried", nil
	})
	job := service.NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://fixture-images.test"), api.model)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{
		{Name: "ingest-asia", Run: func(context.Context) error {
			if paidCreates.Load() == 0 {
				return &apperr.CatalogPartialError{Err: errors.New("private source outage")}
			}
			return nil
		}},
		catalogrunner.EmbeddingSteps(job)[0],
	}, "paid-fixture")
	handler = worker.Handler()
	admission := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.True(t, admission.Admitted)
	original := <-requests
	worker.Wait()
	failed := catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected
	assert.Equal(t, "failed", failed.State)
	assert.Equal(t, "ingest-asia", failed.Step)
	assert.Contains(t, failed.Error, "Partial failure")
	assert.Contains(t, failed.Error, "Manual Restart")
	assert.NotContains(t, failed.Error, "private upstream body")
	require.NotNil(t, failed.Attempt)
	require.Len(t, failed.Attempt.Steps[3].Evidence, 1)
	assert.Equal(t, entity.CatalogReportCount{Name: "Cards in saved submissions (acceptance may be unknown)", Unit: "Cards", Kind: "snapshot", Value: new(int64(1))}, failed.Attempt.Steps[3].Evidence[0].Counts[3])
	replay := httptest.NewRecorder()
	handler.ServeHTTP(replay, original)
	worker.Wait()
	assert.Equal(t, http.StatusConflict, replay.Code, "a consumed request must stay consumed after failure")
	require.Equal(t, int32(1), paidCreates.Load(), "duplicate delivery must not create another paid job")
	var creates int64
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.EmbeddingBatch{}).Count(&creates).Error)
	assert.Equal(t, int64(2), creates, "one unknown create and the pre-existing known job")
	path := "/admin/catalog-runs/" + admission.Run.ID.String()
	previewResponse := api.Get(path+"/restart-preview", c.bearerHeader)
	require.Equal(t, http.StatusOK, previewResponse.Code, previewResponse.Body.String())
	var preview struct {
		Data dto.CatalogRestartPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(previewResponse.Body.Bytes(), &preview))
	assert.True(t, preview.Data.RequiresConfirmation)
	assert.Equal(t, []string{"batches/known"}, preview.Data.Work.KnownJobs)
	assert.Equal(t, http.StatusConflict, api.Post(path+"/retry", c.bearerHeader).Code)
	assert.Equal(t, int32(1), paidCreates.Load(), "unconfirmed Restart must not submit work")
	assert.Equal(t, int64(1), preview.Data.Work.EligibleEmbeddings, "preview includes inputs released only with consent")
	provider.EXPECT().Prepare(mock.Anything, mock.Anything).Return("", errors.New("simulated preparation failure")).Once()
	restartResponse := api.Post(path+"/retry", c.bearerHeader, map[string]any{"previewToken": preview.Data.Token, "confirmUnknownAcceptance": true})
	require.Equal(t, http.StatusOK, restartResponse.Code, restartResponse.Body.String())
	worker.Wait()
	failedPreparation := catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected
	require.Equal(t, "failed", failedPreparation.State)
	assert.Equal(t, int32(1), paidCreates.Load())
	afterPreparation := restartPreview(t, api, c.bearerHeader, admission.Run.ID)
	require.True(t, afterPreparation.RequiresConfirmation, "a preparation failure must not erase unknown provider acceptance")
	assert.Equal(t, http.StatusConflict, api.Post(path+"/retry", c.bearerHeader).Code)
	provider.EXPECT().Prepare(mock.Anything, mock.Anything).Return("files/input", nil).Once()
	restartResponse = api.Post(path+"/retry", c.bearerHeader, map[string]any{"previewToken": afterPreparation.Token, "confirmUnknownAcceptance": true})
	require.Equal(t, http.StatusOK, restartResponse.Code, restartResponse.Body.String())
	var restarted struct {
		Data dto.CatalogRunAdmission `json:"data"`
	}
	require.NoError(t, json.Unmarshal(restartResponse.Body.Bytes(), &restarted))
	restart := restarted.Data
	require.True(t, restart.Admitted)
	assert.Equal(t, admission.Run.ID, restart.Run.ID)
	replacement := <-requests
	worker.Wait()
	assert.NotEqual(t, original.Header.Get("Idempotency-Key"), replacement.Header.Get("Idempotency-Key"))
	assert.Equal(t, int32(2), paidCreates.Load())
	savedRun := catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected
	assert.Equal(t, "success", savedRun.State)
	assert.Equal(t, entity.CatalogReportCount{Name: "Confirmed submitted inputs", Unit: "images", Kind: "attempt-change", Value: new(int64(1))}, savedRun.Attempt.Steps[3].Evidence[0].Counts[4])
	batches, err := repo.ListSubmittedBatches(t.Context())
	require.NoError(t, err)
	require.Len(t, batches, 2)
	assert.Equal(t, "batches/known", batches[0].JobName)
	// A collection quota failure preserves both provider IDs and its wait, without another create.
	provider.EXPECT().Collect(mock.Anything, "batches/known").Return(embedding.Outcome{}, &embedding.CollectionError{Cause: errors.New("quota"), RateLimited: true, RetryAfter: time.Minute}).Once()
	collectionWorker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }}, catalogrunner.EmbeddingSteps(job)[1]}, "paid-fixture")
	handler = collectionWorker.Handler()
	collectionRun := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	collectionWorker.Wait()
	collection := catalogView(t, api, c.bearerHeader, collectionRun.Run.ID).Selected.Attempt
	require.NotNil(t, collection)
	require.Len(t, collection.Steps[4].Evidence, 1)
	assert.Equal(t, "failed", collection.Steps[4].Status)
	assert.Equal(t, int64(1), collectionCounts(t, collection.Steps[4].Evidence)["Collection errors"])
	batches, err = repo.ListSubmittedBatches(t.Context())
	require.NoError(t, err)
	for _, saved := range batches {
		assert.NotNil(t, saved.NextCheckAt)
		assert.NotEmpty(t, saved.JobName)
	}
	// Only fixture deadlines move; this is an explicit collection retry after the quota wait.
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.EmbeddingBatch{}).Where("state = 'submitted'").Update("next_check_at", time.Now().Add(-time.Second)).Error)
	vector := make([]float32, 1536)
	vector[0] = 1
	provider.EXPECT().Collect(mock.Anything, "batches/known").Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{known.ID.String(): vector}}, nil).Once()
	provider.EXPECT().Collect(mock.Anything, "batches/retried").Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{unknown.ID.String(): vector}}, nil).Once()
	collected, err := job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 2, collected.Embedded)
	states, err := repo.CountEmbeddingStates(t.Context(), api.model, "catalog", c.set.Code)
	require.NoError(t, err)
	assert.Equal(t, int64(2), states.Embedded)
	// Recover committed receipts through another attempt without fetching or saving vectors again.
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.EmbeddingBatch{}).Where("state = ?", entity.EmbeddingBatchCollected).Update("state", entity.EmbeddingBatchSubmitted).Error)
	recovery := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs/"+collectionRun.Run.ID.String()+"/retry")
	collectionWorker.Wait()
	recovered := catalogView(t, api, c.bearerHeader, recovery.Run.ID).Selected.Attempt
	require.NotNil(t, recovered)
	counts := collectionCounts(t, recovered.Steps[4].Evidence)
	assert.Equal(t, int64(2), counts["Collected jobs"])
	assert.Equal(t, int64(0), counts["Saved embeddings"])
}

func TestCatalogCollectionKeepsPartialResultsAndRejectsStaleImages(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	good := seedCatalogCard(t, api, c, "good-result", "cards/good")
	missing := seedCatalogCard(t, api, c, "missing-result", "cards/missing")
	stale := seedCatalogCard(t, api, c, "stale-result", "cards/stale")
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	batch := &entity.EmbeddingBatch{JobName: "batches/partial", Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{good.ID.String(): "", missing.ID.String(): "", stale.ID.String(): ""}, Manifest: map[string]entity.EmbeddingBatchImage{stale.ID.String(): {Key: stale.ImageKey, Version: "", Owner: stale.UpdatedBy}}}
	require.NoError(t, repo.CreateBatch(t.Context(), batch, []uuid.UUID{good.ID, missing.ID, stale.ID}))
	require.NoError(t, api.db.WithContext(t.Context()).Model(&stale).Updates(map[string]any{"image_version": "later-admin-version", "updated_by": entity.SourceAdmin}).Error)
	provider := mocks.NewMockBatchEmbedder(t)
	vector := make([]float32, 1536)
	vector[0] = 1
	provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobSucceeded, Vectors: map[string][]float32{good.ID.String(): vector, stale.ID.String(): vector}}, nil).Once()
	job := service.NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://fixture-images.test"), api.model)
	summary, err := job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, summary.Embedded)
	assert.Equal(t, 1, summary.Failed)
	var saved entity.EmbeddingBatch
	require.NoError(t, api.db.First(&saved, "id = ?", batch.ID).Error)
	assert.Equal(t, "success", saved.Outcomes[good.ID.String()])
	assert.Equal(t, "missing", saved.Outcomes[missing.ID.String()])
	assert.Equal(t, "obsolete", saved.Outcomes[stale.ID.String()])
	// Simulate the already-committed vector receipt before the final batch state write.
	require.NoError(t, api.db.WithContext(t.Context()).Model(batch).Update("state", "submitted").Error)
	summary, err = job.CollectBatches(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 1, summary.Collected, "the receipt must not require another provider read")
	pending, err := repo.ListPendingCards(t.Context(), api.model, "catalog", c.set.Code)
	require.NoError(t, err)
	require.Len(t, pending, 2)
	for _, card := range pending {
		assert.NotEqual(t, good.ID, card.ID, "good partial results must not be submitted again")
	}
}

func TestCatalogSessionLossStopsSubmission(t *testing.T) {
	for _, owned := range []bool{false, true} {
		t.Run(map[bool]string{false: "manual", true: "worker-owned nested"}[owned], func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			seedCatalogCard(t, api, c, "lock-loss", "cards/lock-loss")
			runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
			repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
			provider := mocks.NewMockBatchEmbedder(t)
			images := mocks.NewMockImageFetcher(t)
			entered := make(chan context.Context, 1)
			finish := make(chan struct{})
			images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/lock-loss").RunAndReturn(func(ctx context.Context, _ string) (string, []byte, error) {
				entered <- ctx
				<-finish
				return "image/png", catalogPNG, nil
			})
			var effects atomic.Int32
			provider.EXPECT().Prepare(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, []embedding.Image) (string, error) {
				effects.Add(1)
				return "files/forbidden", nil
			}).Maybe()
			provider.EXPECT().Submit(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, embedding.Submission) (string, error) {
				effects.Add(1)
				return "", errors.New("forbidden submit")
			}).Maybe()
			job := service.NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://fixture-images.test"), api.model)
			ctx := t.Context()
			if owned {
				var release func()
				var err error
				ctx, release, err = runs.AcquireExecution(ctx)
				require.NoError(t, err)
				defer release()
			}
			result := make(chan error, 1)
			go func() { _, err := job.SubmitCatalog(ctx, dto.SubmitCatalogRequest{Set: c.set.Code}); result <- err }()
			operationCtx := <-entered
			// Only terminate this disposable fixture database's exact catalog lock holder.
			var pid int
			require.NoError(t, api.db.WithContext(t.Context()).Raw("SELECT l.pid FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid WHERE a.datname=current_database() AND l.locktype='advisory' AND l.classid=0 AND l.objid=78203021 AND l.granted").Scan(&pid).Error)
			require.Positive(t, pid)
			var terminated bool
			require.NoError(t, api.db.WithContext(t.Context()).Raw("SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE pid=? AND datname=current_database()", pid).Scan(&terminated).Error)
			require.True(t, terminated)
			select {
			case <-operationCtx.Done():
			case <-time.After(2 * time.Second):
				assert.Fail(t, "session loss did not cancel the operation context")
			}
			close(finish)
			select {
			case err := <-result:
				require.Error(t, err)
			case <-time.After(5 * time.Second):
				t.Fatal("submission did not stop")
			}
			assert.Zero(t, effects.Load(), "a canceled image fetch must not start a new provider effect")
			var count int64
			require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.EmbeddingBatch{}).Count(&count).Error)
			assert.Zero(t, count, "session loss must stop intent writes")
			next, release, err := runs.AcquireExecution(t.Context())
			require.NoError(t, err)
			assert.NoError(t, next.Err())
			release()
			release()
		})
	}
}
