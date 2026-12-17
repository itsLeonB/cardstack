package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogLiveProgressSurvivesReadsAndSlowWork(t *testing.T) {
	var target http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { target.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "progress-secret"})
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	entered, finish := make(chan struct{}), make(chan struct{})
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(ctx context.Context) error {
		catalogprogress.Record(ctx, "Read source records", 3, new(int64(12)), "source records")
		close(entered)
		<-finish
		return nil
	}}}, "progress-secret")
	target = worker.Handler()
	defer worker.Wait()
	defer close(finish)
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.True(t, admitted.Admitted)
	<-entered
	first := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
	require.NotNil(t, first)
	assert.Equal(t, "Read source records", first.Steps[0].Operation)
	require.NotNil(t, first.Steps[0].Processed)
	assert.Equal(t, int64(3), *first.Steps[0].Processed)
	require.NotNil(t, first.Steps[0].Total)
	assert.Equal(t, int64(12), *first.Steps[0].Total)
	require.Eventually(t, func() bool {
		reloaded := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
		return reloaded.HeartbeatAt != nil && first.HeartbeatAt != nil && reloaded.HeartbeatAt.After(*first.HeartbeatAt)
	}, 9*time.Second, 100*time.Millisecond)
	slow := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
	assert.Equal(t, first.UpdatedAt, slow.UpdatedAt, "heartbeat must not pretend that progress advanced")
	checked := api.Post("/admin/catalog-runs/"+admitted.Run.ID.String()+"/worker-status", c.bearerHeader)
	require.Equal(t, http.StatusOK, checked.Code, checked.Body.String())
	assert.Contains(t, checked.Body.String(), `"status":"unknown"`)
	assert.Equal(t, "running", catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt.Status)
}

func TestCatalogStatusConfirmsInterruptionWithoutRestart(t *testing.T) {
	api := catalogTestAPI(t, config.CatalogWorker{})
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "active", Step: entity.CatalogIngest, AttemptNumber: 1})
	require.NoError(t, err)
	// A real accepted dispatch supplies the attempt identity.
	run.DispatchID = run.ID
	run, err = runs.Update(t.Context(), run)
	require.NoError(t, err)
	attempt := entity.NewCatalogAttempt(run)
	attempt.Steps[0].Status = "running"
	require.NoError(t, runs.SaveAttempt(t.Context(), attempt))
	path := "/admin/catalog-runs/" + run.ID.String() + "/worker-status"
	assert.Equal(t, http.StatusNotFound, api.Post(path).Code)
	checked := api.Post(path, c.bearerHeader)
	require.Equal(t, http.StatusOK, checked.Code, checked.Body.String())
	assert.Contains(t, checked.Body.String(), `"status":"interrupted"`)
	saved := catalogView(t, api, c.bearerHeader, run.ID).Selected
	require.NotNil(t, saved.Attempt)
	assert.Equal(t, "interrupted", saved.Attempt.Status)
	assert.Equal(t, "interrupted", saved.Attempt.Steps[0].Status)
	assert.True(t, saved.Attempt.Complete)
	assert.Equal(t, "active", saved.State, "a status check must not change execution admission")
	assert.Equal(t, 1, saved.AttemptNumber)
}

func TestCatalogStatusWhileAnotherCommandOwnsExecution(t *testing.T) {
	for _, tc := range []struct {
		name     string
		complete bool
		status   string
		want     string
	}{
		{name: "finished attempt", complete: true, status: "completed", want: "completed"},
		{name: "incomplete attempt", status: "running", want: "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := catalogTestAPI(t, config.CatalogWorker{})
			c := api.seedAdminCatalog(t)
			runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
			run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "active", Step: entity.CatalogIngest, AttemptNumber: 1})
			require.NoError(t, err)
			run.DispatchID = run.ID
			run, err = runs.Update(t.Context(), run)
			require.NoError(t, err)
			attempt := entity.NewCatalogAttempt(run)
			attempt.Status, attempt.Complete = tc.status, tc.complete
			require.NoError(t, runs.SaveAttempt(t.Context(), attempt))
			_, release, err := runs.AcquireExecution(t.Context())
			require.NoError(t, err)
			defer release()
			checked := api.Post("/admin/catalog-runs/"+run.ID.String()+"/worker-status", c.bearerHeader)
			require.Equal(t, http.StatusOK, checked.Code, checked.Body.String())
			assert.Contains(t, checked.Body.String(), `"status":"`+tc.want+`"`)
			saved, err := runs.FindAttempt(t.Context(), run.DispatchID)
			require.NoError(t, err)
			assert.Equal(t, tc.status, saved.Status)
			assert.Equal(t, tc.complete, saved.Complete)
		})
	}
}
