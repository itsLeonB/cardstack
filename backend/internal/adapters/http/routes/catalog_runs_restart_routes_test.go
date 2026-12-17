package routes

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func restartPreview(t *testing.T, api testAPI, token string, id uuid.UUID) dto.CatalogRestartPreview {
	t.Helper()
	response := api.Get("/admin/catalog-runs/"+id.String()+"/restart-preview", token)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var out struct {
		Data dto.CatalogRestartPreview `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	return out.Data
}

func TestCatalogRestartPreviewCountsRoutineWork(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := seedCatalogCard(t, api, c, "001", "cards/source")
	confirmed := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, CardID: &card.ID, ExpansionSetID: card.ExpansionSetID, AcceptedExpansionSetID: &card.ExpansionSetID, Number: "001", AcceptedNumber: "001", ImageState: "hosted", ValidatedImageVersion: "v1", HostedImageVersion: "v1", HostedImageKey: "cards/source"}
	for _, name := range []string{"final", "collector", "hosting", "review", "comparison", "metadata", "deleted"} {
		record := confirmed
		record.UpstreamID = name
		switch name {
		case "collector":
			record.Source = entity.SourceTCGCollector
		case "hosting":
			record.ImageState = "validated"
		case "review":
			record.Reason = "number-mismatch"
		case "comparison":
			record.ComparisonFailed = true
		case "metadata":
			record.Reason = "metadata-unavailable"
		case "deleted":
			record.CardID = nil
		}
		require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
	}
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "failed", Step: entity.CatalogIngest})
	require.NoError(t, err)
	preview := restartPreview(t, api, c.bearerHeader, run.ID)
	assert.Equal(t, map[string]int64{"final": 1, "check-asia": 1, "hosting-only": 1, "review": 2, "unfinished": 2}, preview.Work.SourceRecords)
	assert.Equal(t, int64(1), preview.Work.EligibleEmbeddings)
}

func TestCatalogRestartRechecksPreviewAndSerializesLegacyAttempts(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "restart-fixture"})
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	legacy, err := runs.Insert(t.Context(), entity.CatalogRun{State: "failed", Step: entity.CatalogHostImages, Outcomes: entity.CatalogIngestionOutcomes{NewCards: 91}})
	require.NoError(t, err)
	entered, finish := make(chan struct{}), make(chan struct{})
	var executions atomic.Int32
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogHostImages, Run: func(ctx context.Context) error {
		executions.Add(1)
		close(entered)
		select {
		case <-finish:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}}}, "restart-fixture")
	handler = worker.Handler()
	defer worker.Wait()
	defer close(finish)
	path := "/admin/catalog-runs/" + legacy.ID.String()
	assert.Equal(t, http.StatusNotFound, api.Get(path+"/restart-preview").Code)
	preview := restartPreview(t, api, c.bearerHeader, legacy.ID)
	assert.Equal(t, []string{entity.CatalogIngest}, preview.Retained)
	assert.Equal(t, []string{entity.CatalogHostImages, entity.CatalogHostAssets, entity.CatalogSubmitEmbeddings, entity.CatalogCollectEmbeddings}, preview.Repeated)
	assert.False(t, preview.RequiresConfirmation)
	assert.Equal(t, int32(0), executions.Load(), "preview and cancellation must not dispatch")
	seedCatalogCard(t, api, c, "new-eligible", "cards/new-eligible")
	response := api.Post(path+"/retry", c.bearerHeader, map[string]any{"previewToken": preview.Token})
	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Empty(t, catalogView(t, api, c.bearerHeader, legacy.ID).Attempts)
	preview = restartPreview(t, api, c.bearerHeader, legacy.ID)
	assert.Equal(t, int64(1), preview.Work.EligibleEmbeddings)
	var wg sync.WaitGroup
	var admitted atomic.Int32
	for range 6 {
		wg.Go(func() {
			response := api.Post(path+"/retry", c.bearerHeader, map[string]any{"previewToken": preview.Token})
			if response.Code == http.StatusOK {
				var out struct {
					Data dto.CatalogRunAdmission `json:"data"`
				}
				assert.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
				if out.Data.Admitted {
					admitted.Add(1)
				}
			} else {
				assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
			}
		})
	}
	wg.Wait()
	assert.LessOrEqual(t, admitted.Load(), int32(1))
	if admitted.Load() == 0 {
		// Admission can overlap dispatch; an unconsumed ticket needs one explicit retry.
		fresh := restartPreview(t, api, c.bearerHeader, legacy.ID)
		retry := api.Post(path+"/retry", c.bearerHeader, map[string]any{"previewToken": fresh.Token})
		require.Equal(t, http.StatusOK, retry.Code, retry.Body.String())
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		require.FailNow(t, "worker did not start after explicit Restart")
	}
	assert.Equal(t, int32(1), executions.Load())
	saved := catalogView(t, api, c.bearerHeader, legacy.ID)
	require.NotNil(t, saved.Selected.Attempt)
	assert.Equal(t, 1, saved.Selected.Attempt.Number)
	assert.Equal(t, 91, saved.Selected.Outcomes.NewCards, "legacy totals remain on the run")
	require.NotNil(t, saved.Selected.LegacyOutcomes)
	assert.Equal(t, 91, saved.Selected.LegacyOutcomes.NewCards)
	assert.Equal(t, http.StatusConflict, api.Get(path+"/restart-preview", c.bearerHeader).Code, "a live worker must block the preview even before its heartbeat is stale")
	// A stale report is not permission to take execution away from the live worker.
	require.NoError(t, api.db.WithContext(t.Context()).Model(&entity.CatalogAttempt{}).Where("run_id = ?", legacy.ID).Update("heartbeat_at", time.Now().Add(-time.Hour)).Error)
	assert.Equal(t, http.StatusConflict, api.Get(path+"/restart-preview", c.bearerHeader).Code, "stale heartbeat must not permit a preview without execution ownership")
	response = api.Post(path+"/retry", c.bearerHeader, map[string]any{"previewToken": preview.Token})
	assert.Equal(t, http.StatusOK, response.Code, response.Body.String())
	assert.Equal(t, int32(1), executions.Load())
}

func TestCatalogRestartBlocksRiskThatAppearsAfterDispatch(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "changed-risk"})
	c := api.seedAdminCatalog(t)
	card := seedCatalogCard(t, api, c, "pending", "cards/pending")
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "failed", Step: entity.CatalogIngest})
	require.NoError(t, err)
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	// No provider expectations: no external request is allowed before fresh consent.
	job := service.NewEmbeddingService(repo, mocks.NewMockBatchEmbedder(t), mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://fixture-images.test"), api.model)
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(ctx context.Context) error {
		return repo.CreateBatch(ctx, &entity.EmbeddingBatch{State: "uncertain", Model: api.model, Source: "catalog"}, []uuid.UUID{card.ID})
	}}, catalogrunner.EmbeddingSteps(job)[0]}, "changed-risk")
	handler = worker.Handler()
	preview := restartPreview(t, api, c.bearerHeader, run.ID)
	require.False(t, preview.RequiresConfirmation)
	response := api.Post("/admin/catalog-runs/"+run.ID.String()+"/retry", c.bearerHeader, map[string]any{"previewToken": preview.Token})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	worker.Wait()
	saved := catalogView(t, api, c.bearerHeader, run.ID).Selected
	require.NotNil(t, saved.Attempt)
	assert.Equal(t, "failed", saved.State)
	assert.Equal(t, entity.CatalogSubmitEmbeddings, saved.Step)
	assert.Equal(t, "failed", saved.Attempt.Steps[3].Status)
	updated := restartPreview(t, api, c.bearerHeader, run.ID)
	assert.True(t, updated.RequiresConfirmation)
	assert.NotEqual(t, preview.Token, updated.Token)
	response = api.Post("/admin/catalog-runs/"+run.ID.String()+"/retry", c.bearerHeader, map[string]any{"previewToken": preview.Token, "confirmUnknownAcceptance": true})
	assert.Equal(t, http.StatusConflict, response.Code, response.Body.String())
	assert.Len(t, catalogView(t, api, c.bearerHeader, run.ID).Attempts, 1)
}
