package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogRunHistoryKeepsAttemptSnapshots(t *testing.T) {
	const secret = "history-test-worker"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	readHistory := func() []dto.CatalogRunSummary {
		t.Helper()
		return catalogView(t, api, c.bearerHeader, uuid.Nil).Runs
	}
	assert.Empty(t, readHistory())
	assert.Nil(t, catalogView(t, api, c.bearerHeader, uuid.Nil).Selected)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	broken := true
	reviews := 7
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{
		{Name: entity.CatalogIngest, Ingest: func(context.Context) (entity.CatalogIngestionOutcomes, error) {
			return entity.CatalogIngestionOutcomes{PendingReview: reviews, NewCards: 3}, nil
		}},
		{Name: entity.CatalogHostImages, Run: func(context.Context) error {
			if broken {
				return errors.New("simulated upload failure")
			}
			return nil
		}},
	}, secret)
	handler = worker.Handler()
	first := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	failed := catalogView(t, api, c.bearerHeader, first.Run.ID).Selected.Attempt
	require.NotNil(t, failed)
	assert.Equal(t, 7, failed.Steps[0].Outcomes.PendingReview)
	broken = false
	reviews = 2
	startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs/"+first.Run.ID.String()+"/retry")
	worker.Wait()
	second := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	latest := catalogView(t, api, c.bearerHeader, uuid.Nil)
	require.NotNil(t, latest.Selected)
	assert.Equal(t, second.Run.ID, latest.Selected.ID)
	require.NotNil(t, latest.Selected.Attempt)
	require.NotNil(t, latest.Selected.Attempt.Steps[0].Outcomes)
	assert.Equal(t, 2, latest.Selected.Attempt.Steps[0].Outcomes.PendingReview)
	history := readHistory()
	require.Len(t, history, 2)
	assert.Equal(t, second.Run.ID, history[0].ID)
	assert.Equal(t, "success", history[0].State)
	assert.Equal(t, 1, history[0].AttemptCount)
	assert.Equal(t, first.Run.ID, history[1].ID)
	assert.Equal(t, 2, history[1].AttemptCount)
	assert.False(t, history[0].CreatedAt.IsZero())
	historical := catalogView(t, api, c.bearerHeader, first.Run.ID, 1)
	require.NotNil(t, historical.Selected)
	assert.Equal(t, failed, historical.Selected.Attempt, "Restart and a new run must preserve past review counts and step results")
	assert.Equal(t, first.Run.ID, historical.Selected.ID)
	assert.Nil(t, catalogView(t, api, c.bearerHeader, second.Run.ID, 2).Selected.Attempt, "never return an attempt from another run")
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/catalog-runs?run="+uuid.NewString(), c.bearerHeader).Code)
	for _, token := range []string{"", bearer(api.tokenFor(t, "history-reader@example.test"))} {
		assert.Equal(t, http.StatusNotFound, api.Get("/admin/catalog-runs", token).Code)
		assert.Equal(t, http.StatusNotFound, api.Get("/admin/catalog-runs?run="+first.Run.ID.String()+"&attempt=1", token).Code)
	}
	legacy, err := runs.Insert(t.Context(), entity.CatalogRun{State: "failed", Step: entity.CatalogIngest, Outcomes: entity.CatalogIngestionOutcomes{PendingReview: 19}})
	require.NoError(t, err)
	savedLegacy := catalogView(t, api, c.bearerHeader, legacy.ID)
	require.NotNil(t, savedLegacy.Selected)
	assert.Nil(t, savedLegacy.Selected.Attempt)
	assert.Empty(t, savedLegacy.Attempts)
	assert.Equal(t, 19, savedLegacy.Selected.Outcomes.PendingReview)
	history = readHistory()
	require.Len(t, history, 3)
	assert.Equal(t, legacy.ID, history[0].ID)
	assert.Zero(t, history[0].AttemptCount)
}
