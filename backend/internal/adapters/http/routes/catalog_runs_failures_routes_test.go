package routes

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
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

func TestCatalogRepairFirstSavesIndependentFailures(t *testing.T) {
	for _, tc := range []struct {
		name                                    string
		partial, unknownListing, snapshotErrors bool
	}{
		{name: "complete assessment before image selection failure"},
		{name: "known blocked creates survive image selection failure", partial: true},
		{name: "unknown listing keeps blocked creates unknown", partial: true, unknownListing: true},
		{name: "independent failures survive Source evidence", partial: true, snapshotErrors: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const secret = "independent-failure-worker"
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
			c := api.seedAdminCatalog(t)
			req := dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Deferred Card", Category: "Pokémon"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "safe-id", Number: "001"}}
			sources := []service.CardDiscoverySource{
				{Source: entity.SourcePokemonAsia, Discover: func(ctx context.Context, writer service.CardIngestionService) error {
					if !tc.unknownListing {
						service.ReportCardDiscovery(writer, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, Operation: "list-expansion-sets", Count: 1})
						service.ReportCardDiscovery(writer, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, Operation: "list-source-records", Count: 1})
					}
					if _, err := writer.Save(ctx, req); err != nil {
						return err
					}
					if tc.partial {
						service.ReportCardDiscovery(writer, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, Operation: "fetch-source-detail", RecordID: "other-id", Failed: true, Cause: context.DeadlineExceeded})
						return &apperr.CatalogPartialError{Err: context.DeadlineExceeded}
					}
					return nil
				}},
				{Source: entity.SourceTCGCollector, Discover: func(_ context.Context, writer service.CardIngestionService) error {
					service.ReportCardDiscovery(writer, dto.CardDiscoveryEvent{Source: entity.SourceTCGCollector, Operation: "list-expansion-sets", Count: 0})
					return nil
				}},
			}
			cards := mocks.NewMockCardRepository(t)
			var snapshotStarted atomic.Bool
			var imageErr error = ungerr.ForbiddenError("private-secret /private/file")
			if tc.snapshotErrors {
				imageErr = errors.Join(&apperr.CatalogPartialError{Err: context.DeadlineExceeded}, imageErr, imageErr)
			}
			cards.EXPECT().ListImageIDs(mock.Anything).Run(func(context.Context) { snapshotStarted.Store(true) }).Return(nil, imageErr)
			cards.EXPECT().ImageReportCounts(mock.Anything).Return(repository.CardImageReportCounts{}, nil)
			if tc.snapshotErrors {
				cards.EXPECT().CountWithoutHostedImage(mock.Anything).Return(0, ungerr.ForbiddenError("private-secret count"))
				require.NoError(t, api.db.Callback().Query().Before("gorm:query").Register("fail-source-snapshot", func(db *gorm.DB) {
					if snapshotStarted.Load() && db.Statement.Table == "card_source_records" {
						db.Error = errors.New("private-secret /private/file")
					}
				}))
				defer func() { require.NoError(t, api.db.Callback().Query().Remove("fail-source-snapshot")) }()
			} else {
				cards.EXPECT().CountWithoutHostedImage(mock.Anything).Return(0, nil)
			}
			sourceRepo := repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))
			images := service.NewCatalogImageService(crud.NewTransactor(api.db), cards, nil, sourceRepo)
			ingestion := service.NewCardIngestionRunService(resolutionIngester(api), sources, images)
			worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: entity.CatalogIngest, Ingest: ingestion.RepairFirst}}, secret)
			defer worker.Wait()
			handler = worker.Handler()
			admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
			require.True(t, admitted.Admitted)
			worker.Wait()
			saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID, 1).Selected.Attempt
			require.NotNil(t, saved)
			require.True(t, saved.Complete)
			report := saved.Steps[0]
			require.NotNil(t, report.Outcomes)
			require.Len(t, report.Outcomes.Sources, 2)
			source := report.Outcomes.Sources[0]
			if tc.unknownListing {
				assert.Nil(t, source.BlockedCreations)
			} else {
				require.NotNil(t, source.BlockedCreations)
				want := 0
				if tc.partial {
					want = 1
				}
				assert.Equal(t, want, *source.BlockedCreations)
			}
			require.NotNil(t, report.Outcomes.Sources[1].BlockedCreations)
			assert.Zero(t, *report.Outcomes.Sources[1].BlockedCreations)
			if tc.partial {
				assert.NotEmpty(t, source.BlockedReason)
			}
			wantGroups := 1
			if tc.partial {
				wantGroups++
			}
			if tc.snapshotErrors {
				wantGroups += 3
			}
			require.Len(t, report.Failures, wantGroups)
			operations := map[string]string{}
			var imageReasons []string
			for _, failure := range report.Failures {
				if failure.Operation == "repair-card-images" {
					imageReasons = append(imageReasons, failure.Reason)
				}
				operations[failure.Operation] = failure.Reason
				assert.Nil(t, failure.AffectedCount)
			}
			assert.Equal(t, "Access was denied.", operations["repair-card-images"])
			if tc.partial {
				assert.Equal(t, "The operation timed out.", operations["fetch-source-detail"])
				assert.NotContains(t, operations, "discover-source", "a partial summary must not duplicate Source evidence")
			}
			if tc.snapshotErrors {
				assert.ElementsMatch(t, []string{"The operation timed out.", "Access was denied."}, imageReasons)
				assert.Equal(t, "Operation failed.", operations["list-source-records"])
				assert.Equal(t, "Access was denied.", operations["count-unhosted-cards"])
				assert.Nil(t, report.Outcomes.CardsWithoutHostedImage)
				require.NotNil(t, report.Outcomes.SourceCountsAvailable)
				assert.False(t, *report.Outcomes.SourceCountsAvailable)
			}
			copied, err := json.Marshal(saved)
			require.NoError(t, err)
			assert.NotContains(t, string(copied), "private-secret")
			assert.NotContains(t, string(copied), "/private/file")
		})
	}
}
