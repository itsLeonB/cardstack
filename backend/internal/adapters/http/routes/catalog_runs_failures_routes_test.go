package routes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func savedCatalogFailureReports(t *testing.T, steps []catalogrunner.Step) []entity.CatalogStepReport {
	t.Helper()
	const secret = "failure-details-worker"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), steps, secret)
	defer worker.Wait()
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.True(t, admitted.Admitted)
	worker.Wait()
	view := catalogView(t, api, c.bearerHeader, admitted.Run.ID)
	require.NotNil(t, view.Selected.Attempt)
	assert.True(t, view.Selected.Attempt.Complete)
	// Reopen the saved outcome, not a worker's in-memory return value.
	reopened := catalogView(t, api, c.bearerHeader, admitted.Run.ID, 1)
	bytes, err := json.Marshal(reopened)
	require.NoError(t, err)
	assert.NotContains(t, string(bytes), "private-secret")
	assert.NotContains(t, string(bytes), "/private/file")
	return reopened.Selected.Attempt.Steps
}

func TestCatalogSavedFailureDetails(t *testing.T) {
	reports := savedCatalogFailureReports(t, []catalogrunner.Step{
		{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }},
		{Name: entity.CatalogHostImages, Run: func(context.Context) error {
			return errors.New("Bearer private-secret\nstack trace: /private/file.go:42")
		}},
	})
	index := slices.IndexFunc(reports, func(step entity.CatalogStepReport) bool { return step.Name == entity.CatalogHostImages })
	require.NotEqual(t, -1, index, "expected host-images step in saved report")
	require.Len(t, reports[index].Failures, 1)
	failure := reports[index].Failures[0]
	assert.Equal(t, "Operation failed.", failure.Reason)
	assert.Nil(t, failure.AffectedCount)
	assert.Empty(t, failure.Identifiers)
	assert.False(t, failure.RecordedAt.IsZero())
	assert.Contains(t, failure.Action, "Restart")
}

func TestCatalogSavedGroupedSourceFailuresAndWarnings(t *testing.T) {
	reports := savedCatalogFailureReports(t, []catalogrunner.Step{{Name: entity.CatalogIngest, Ingest: func(context.Context) (entity.CatalogIngestionOutcomes, error) {
		return entity.CatalogIngestionOutcomes{MissingSourceImages: 3, InvalidSourceImages: 2, PendingReview: 4, Sources: []entity.CatalogSourceReport{
			{Source: "pokemon-asia", Status: "partially-failed", Failures: []entity.CatalogSourceFailure{
				{Operation: "compare-source-image", Reason: "safe", RecordID: "123"},
				{Operation: "compare-source-image", Reason: "safe", RecordID: "124"},
				{Operation: "compare-source-image", Reason: "safe", RecordID: "123"},
			}},
			{Source: "tcgcollector", Status: "partially-failed", Failures: []entity.CatalogSourceFailure{
				{Operation: "discover-source", Reason: "safe", Code: "timeout"},
			}},
		}}, &apperr.CatalogPartialError{Err: errors.New("private-secret")}
	}}})
	failures := reports[0].Failures
	require.Len(t, failures, 5)
	assert.Equal(t, "pokemon-asia", failures[0].Source)
	assert.Equal(t, []string{"123", "124"}, failures[0].Identifiers)
	require.NotNil(t, failures[0].AffectedCount)
	assert.Equal(t, 2, *failures[0].AffectedCount)
	assert.Equal(t, "Card Source Records", failures[0].Unit)
	assert.Equal(t, "tcgcollector", failures[1].Source)
	assert.Nil(t, failures[1].AffectedCount)
	assert.Contains(t, failures[1].Impact, "New Cards are blocked")
	assert.Equal(t, "The operation timed out.", failures[1].Reason)
	for i, count := range []int{3, 2, 4} {
		assert.Equal(t, "warning", failures[i+2].Severity)
		require.NotNil(t, failures[i+2].AffectedCount)
		assert.Equal(t, count, *failures[i+2].AffectedCount)
		assert.Contains(t, failures[i+2].Action, "do not require Restart")
	}
}
