package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"gorm.io/gorm"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogRecoveryNeedsTheSameRecheck(t *testing.T) {
	const secret = "recheck-test"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	var execution int
	var historyUnavailable atomic.Bool
	require.NoError(t, api.db.Callback().Query().Before("gorm:query").Register("history-read-outage", func(db *gorm.DB) {
		if db.Statement.Table == "catalog_attempts" && db.Statement.Clauses["FOR"].Expression == nil && historyUnavailable.Load() {
			db.Error = errors.New("simulated history read outage")
		}
	}))
	defer func() { require.NoError(t, api.db.Callback().Query().Remove("history-read-outage")) }()
	entered, finish := make(chan struct{}), make(chan struct{})
	ctx, cancel := context.WithCancel(t.Context())
	worker := catalogrunner.NewWorker(ctx, runs, []catalogrunner.Step{
		{Name: entity.CatalogIngest, Ingest: func(context.Context) (entity.CatalogIngestionOutcomes, error) {
			execution++
			asia := entity.CatalogSourceReport{Source: entity.SourcePokemonAsia, Status: "partially-failed", ExpansionSets: new(1), ListingSize: new(3)}
			collector := entity.CatalogSourceReport{Source: entity.SourceTCGCollector, Status: "completed", ExpansionSets: new(1), ListingSize: new(1)}
			var err error = &apperr.CatalogPartialError{Err: errors.New("private")}
			switch execution {
			case 1:
				asia.Failures = []entity.CatalogSourceFailure{{Operation: "fetch-source-detail", RecordID: "101"}, {Operation: "fetch-source-detail", RecordID: "102"}}
				collector.Status = "partially-failed"
				collector.ListingSize = nil
				collector.Failures = []entity.CatalogSourceFailure{{Operation: "list-source-records"}}
			case 2:
				asia.Failures = []entity.CatalogSourceFailure{{Operation: "fetch-source-detail", RecordID: "102"}, {Operation: "fetch-source-detail", RecordID: "103"}}
			case 3:
				historyUnavailable.Store(true)
				asia.Status = "completed"
				asia.Unchanged = 2
				asia.FetchedDetails = map[string]bool{"102": true}
				err = nil
			}
			return entity.CatalogIngestionOutcomes{Sources: []entity.CatalogSourceReport{asia, collector}, PendingReview: 1}, err
		}},
		{Name: entity.CatalogHostImages, Run: func(ctx context.Context) error {
			if execution == 3 {
				close(entered)
				select {
				case <-finish:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		}},
	}, secret)
	defer func() { cancel(); worker.Wait() }()
	handler = worker.Handler()
	first := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	retry := "/admin/catalog-runs/" + first.Run.ID.String() + "/retry"
	require.True(t, startCatalogRun(t, api, c.bearerHeader, retry).Admitted)
	worker.Wait()
	second := catalogView(t, api, c.bearerHeader, first.Run.ID).Selected.Attempt
	assert.Equal(t, 1, second.Summary.FailureGroups)
	assert.Equal(t, 1, second.Summary.WarningGroups)
	comparison := second.Recovery
	require.NotNil(t, comparison)
	assert.Empty(t, comparison.Recovered, "a complete listing can cover a different set selection")
	require.Len(t, comparison.Unresolved, 2)
	assert.Equal(t, []string{"101"}, comparison.Unresolved[0].Identifiers)
	assert.Equal(t, "list-source-records", comparison.Unresolved[1].Operation)
	require.Len(t, comparison.Recurring, 1)
	assert.Equal(t, []string{"102"}, comparison.Recurring[0].Identifiers)
	require.Len(t, comparison.New, 1)
	assert.Equal(t, []string{"103"}, comparison.New[0].Identifiers)
	require.True(t, startCatalogRun(t, api, c.bearerHeader, retry).Admitted)
	<-entered
	historyUnavailable.Store(false)
	live := catalogView(t, api, c.bearerHeader, first.Run.ID).Selected.Attempt
	assert.False(t, live.Complete)
	assert.Empty(t, live.Recovery.Recovered)
	close(finish)
	worker.Wait()
	final := catalogView(t, api, c.bearerHeader, first.Run.ID).Selected.Attempt
	require.Len(t, final.Recovery.Recovered, 1)
	assert.Equal(t, []string{"102"}, final.Recovery.Recovered[0].Identifiers)
	require.Len(t, final.Recovery.Unresolved, 3)
	assert.Equal(t, []string{"101"}, final.Recovery.Unresolved[0].Identifiers)
	assert.Equal(t, "list-source-records", final.Recovery.Unresolved[1].Operation)
	assert.Equal(t, []string{"103"}, final.Recovery.Unresolved[2].Identifiers)
	assert.Equal(t, second, catalogView(t, api, c.bearerHeader, first.Run.ID, 2).Selected.Attempt)
}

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
	restart := catalogView(t, api, c.bearerHeader, first.Run.ID).Selected.Attempt
	require.NotNil(t, restart)
	assert.Nil(t, restart.Summary.PendingReview)
	assert.Nil(t, restart.Summary.NewCards)
	require.NotNil(t, restart.Recovery)
	assert.Empty(t, restart.Recovery.Recovered)
	require.Len(t, restart.Recovery.Unresolved, 1)
	assert.Equal(t, entity.CatalogHostImages, restart.Recovery.Unresolved[0].Operation)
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

func TestCatalogVersionOneTotalsKeepTheirOriginalMeaning(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "active", Step: entity.CatalogIngest, DispatchID: uuid.New(), AttemptNumber: 1})
	require.NoError(t, err)
	report := entity.NewCatalogAttempt(run)
	report.Version, report.Complete, report.Status = 1, true, "completed"
	report.Steps[0].Status = "completed"
	report.Steps[0].Outcomes = &entity.CatalogIngestionOutcomes{NewCards: 3, MetadataTakeovers: 2, PendingReview: 5}
	require.NoError(t, runs.SaveAttempt(t.Context(), report))
	saved := catalogView(t, api, c.bearerHeader, run.ID).Selected.Attempt
	require.NotNil(t, saved)
	assert.Nil(t, saved.Summary.NewCards)
	assert.Nil(t, saved.Summary.UpdatedCards)
	assert.Nil(t, saved.Summary.PendingReview)
	assert.Nil(t, saved.Summary.ImageRepairs)
	assert.Equal(t, 3, saved.Steps[0].Outcomes.NewCards)
	assert.Equal(t, 5, saved.Steps[0].Outcomes.PendingReview)
}
