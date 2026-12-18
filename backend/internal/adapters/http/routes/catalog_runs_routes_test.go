package routes

import (
	"context"

	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/ratelimit"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// Each fixture has its own database on the shared compose Postgres; no live domain rows are touched.
func catalogTestAPI(t *testing.T, worker ...config.CatalogWorker) testAPI {
	t.Helper()
	_, base := openTestDB(t)
	name := "catalog_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err := base.Exec(`CREATE DATABASE "` + name + `"`)
	require.NoError(t, err)
	t.Cleanup(func() { _, err := base.Exec(`DROP DATABASE "` + name + `" WITH (FORCE)`); assert.NoError(t, err) })
	t.Setenv("DB_NAME", name)
	unreachable := config.Tier{PerMinute: 1_000_000, Burst: 1_000_000}
	return newTestAPIWithPhotoBucket(t, ratelimit.NewLimits(config.RateLimit{User: unreachable, Search: unreachable, Facets: unreachable, Shared: unreachable}, time.Now), []string{adminEmail}, 0, true, false, worker...)
}

func startCatalogRun(t *testing.T, api testAPI, token, path string) dto.CatalogRunAdmission {
	t.Helper()
	res := api.Post(path, token)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var out struct {
		Data dto.CatalogRunAdmission `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
	return out.Data
}

func catalogView(t *testing.T, api testAPI, token string, id uuid.UUID, attempt ...int) dto.CatalogRunView {
	t.Helper()
	path := "/admin/catalog-runs"
	if id != uuid.Nil {
		path += "?run=" + id.String()
	}
	if len(attempt) > 0 {
		separator := "?"
		if strings.Contains(path, "?") {
			separator = "&"
		}
		path += separator + "attempt=" + fmt.Sprint(attempt[0])
	}
	res := api.Get(path, token)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	var out struct {
		Data dto.CatalogRunView `json:"data"`
	}
	require.NoError(t, json.Unmarshal(res.Body.Bytes(), &out))
	return out.Data
}

func seedCatalogCard(t *testing.T, api testAPI, c adminCatalog, localID, imageKey string) entity.Card {
	t.Helper()
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: localID, Name: "Fixture " + localID, Category: "Pokémon", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, SourceImageURL: "https://asia.pokemon-card.com/fixture/" + localID, ImageKey: imageKey}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&card).Error)
	return card
}

func TestCatalogHTTPBoundaryAndSavedStepRestart(t *testing.T) {
	const secret = "private-worker-token"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	entered, finish := make(chan struct{}), make(chan struct{})
	var first, later atomic.Int32
	var broken atomic.Bool
	broken.Store(true)
	ctx, cancel := context.WithCancel(t.Context())
	worker := catalogrunner.NewWorker(ctx, runs, []catalogrunner.Step{
		{Name: "ingest-asia", Run: func(ctx context.Context) error {
			first.Add(1)
			seedCatalogCard(t, api, c, "committed-before-failure", "")
			close(entered)
			select {
			case <-finish:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		}},
		{Name: "host-images", Run: func(context.Context) error {
			later.Add(1)
			if broken.Load() {
				return errors.New("private-provider-error")
			}
			return nil
		}},
	}, secret)
	handler = worker.Handler()
	defer func() { cancel(); worker.Wait() }()

	// The public route still enforces Admin authentication before it can create work.
	assert.Equal(t, http.StatusNotFound, api.Post("/admin/catalog-runs").Code)
	var wg sync.WaitGroup
	results := make(chan dto.CatalogRunAdmission, 8)
	for range 8 {
		wg.Go(func() { results <- startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs") })
	}
	wg.Wait()
	close(results)
	admitted := 0
	var id uuid.UUID
	for result := range results {
		if result.Admitted {
			admitted++
		}
		if id == uuid.Nil {
			id = result.Run.ID
		}
		assert.Equal(t, id, result.Run.ID)
	}
	assert.Equal(t, 1, admitted)
	<-entered
	assert.Equal(t, int32(1), first.Load())
	for _, authorization := range []string{"", "Bearer wrong"} {
		request, err := http.NewRequest(http.MethodPost, server.URL+"/internal/catalog-runs/"+id.String()+"/start", nil)
		require.NoError(t, err)
		request.Header.Set("Authorization", authorization)
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		assert.Equal(t, http.StatusUnauthorized, response.StatusCode)
		require.NoError(t, response.Body.Close())
	}
	for _, ticket := range []string{"", "not-a-uuid", uuid.Nil.String()} {
		request, err := http.NewRequest(http.MethodPost, server.URL+"/internal/catalog-runs/"+id.String()+"/start", nil)
		require.NoError(t, err)
		request.Header.Set("Authorization", "Bearer "+secret)
		request.Header.Set("Idempotency-Key", ticket)
		response, err := http.DefaultClient.Do(request)
		require.NoError(t, err)
		assert.Equal(t, http.StatusBadRequest, response.StatusCode)
		require.NoError(t, response.Body.Close())
	}
	request, err := http.NewRequest(http.MethodPost, server.URL+"/internal/catalog-runs/not-a-uuid/start", nil)
	require.NoError(t, err)
	request.Header.Set("Authorization", "Bearer "+secret)
	response, err := http.DefaultClient.Do(request)
	require.NoError(t, err)
	assert.Equal(t, http.StatusBadRequest, response.StatusCode)
	require.NoError(t, response.Body.Close())
	// A second worker object shares the database lock, not just the local mutex.
	other := catalogrunner.NewWorker(ctx, runs, nil, secret)
	recorder := httptest.NewRecorder()
	duplicate := httptest.NewRequest(http.MethodPost, "/internal/catalog-runs/"+id.String()+"/start", nil)
	duplicate.Header.Set("Authorization", "Bearer "+secret)
	duplicate.Header.Set("Idempotency-Key", uuid.NewString())
	other.Handler().ServeHTTP(recorder, duplicate)
	assert.Equal(t, http.StatusConflict, recorder.Code)

	close(finish)
	worker.Wait()
	view := catalogView(t, api, c.bearerHeader, id)
	require.NotNil(t, view.Selected)
	assert.Equal(t, "failed", view.Selected.State)
	assert.Equal(t, "host-images", view.Selected.Step)
	require.NotNil(t, view.Selected.Attempt, "the saved attempt must survive a fresh Admin API read")
	assert.Equal(t, 1, view.Selected.Attempt.Number)
	assert.True(t, view.Selected.Attempt.Complete)
	require.Len(t, view.Selected.Attempt.Steps, 5)
	assert.Equal(t, "completed", view.Selected.Attempt.Steps[0].Status)
	assert.Equal(t, "failed", view.Selected.Attempt.Steps[1].Status)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/catalog-runs").Code)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/catalog-runs", bearer(api.tokenFor(t, "reader@example.test"))).Code)
	assert.NotContains(t, view.Selected.Error, "private-provider-error")
	assert.NotContains(t, api.Get("/admin/catalog-runs", c.bearerHeader).Body.String(), secret)
	var count int64
	require.NoError(t, api.db.Model(&entity.Card{}).Where("local_id = ?", "committed-before-failure").Count(&count).Error)
	assert.Equal(t, int64(1), count)
	broken.Store(false)
	restart := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs/"+id.String()+"/retry")
	assert.True(t, restart.Admitted)
	assert.Equal(t, id, restart.Run.ID)
	worker.Wait()
	reloaded := catalogView(t, api, c.bearerHeader, id)
	assert.Equal(t, "success", reloaded.Selected.State)
	require.NotNil(t, reloaded.Selected.Attempt)
	assert.Equal(t, 2, reloaded.Selected.Attempt.Number)
	historical := catalogView(t, api, c.bearerHeader, id, 1)
	require.NotNil(t, historical.Selected.Attempt)
	assert.Equal(t, 1, historical.Selected.Attempt.Number)
	assert.Equal(t, "failed", historical.Selected.Attempt.Status)
	assert.Equal(t, "completed", historical.Selected.Attempt.Steps[0].Status)
	assert.Equal(t, "success", historical.Selected.State, "historical report selection must keep the current checkpoint")
	require.Len(t, historical.Attempts, 2)
	assert.Equal(t, 2, historical.Attempts[0].Number)
	assert.Equal(t, 1, historical.Attempts[1].Number)

	assert.Equal(t, int32(1), first.Load(), "Restart must not run the earlier successful step")
	assert.Equal(t, int32(2), later.Load())
	require.NoError(t, api.db.Model(&entity.CatalogRun{}).Count(&count).Error)
	assert.Equal(t, int64(1), count, "Restart must reuse the same row")
	otherRun, err := runs.Insert(t.Context(), entity.CatalogRun{State: "failed", Step: entity.CatalogHostImages})
	require.NoError(t, err)
	scoped := catalogView(t, api, c.bearerHeader, otherRun.ID, 1)
	assert.Nil(t, scoped.Selected.Attempt, "attempt numbers belong to one run")
	assert.Empty(t, scoped.Attempts)
}

func TestCatalogAttemptReportingOutageDoesNotReplayWork(t *testing.T) {
	for _, phase := range []string{"create", "update"} {
		for _, permanent := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/permanent=%t", phase, permanent), func(t *testing.T) {
				const secret = "report-test-token"
				var handler http.Handler
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
				defer server.Close()
				api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
				c := api.seedAdminCatalog(t)
				runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
				var failures, work atomic.Int32
				outage := func(db *gorm.DB) {
					if db.Statement.Table == "catalog_attempts" && (permanent || failures.Add(1) <= 2) {
						db.Error = errors.New("simulated report write outage")
					}
				}
				if phase == "create" {
					require.NoError(t, api.db.Callback().Create().Before("gorm:create").Register("report-outage", outage))
					defer func() { require.NoError(t, api.db.Callback().Create().Remove("report-outage")) }()
				} else {
					require.NoError(t, api.db.Callback().Update().Before("gorm:update").Register("report-outage", outage))
					defer func() { require.NoError(t, api.db.Callback().Update().Remove("report-outage")) }()
				}
				worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: "ingest-asia", Run: func(context.Context) error {
					work.Add(1)
					if phase == "create" && !permanent {
						assert.NotNil(t, catalogView(t, api, c.bearerHeader, uuid.Nil).Selected.Attempt, "retry the initial report write before catalog work")
					}
					return nil
				}}}, secret)
				handler = worker.Handler()
				admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
				worker.Wait()
				saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID)
				assert.Equal(t, "success", saved.Selected.State)
				assert.Equal(t, int32(1), work.Load(), "report failures must not repeat or block catalog work")
				assert.Equal(t, 1, saved.Selected.AttemptNumber)
				if phase == "create" && permanent {
					assert.Nil(t, saved.Selected.Attempt)
				} else {
					require.NotNil(t, saved.Selected.Attempt)
					assert.Equal(t, !permanent, saved.Selected.Attempt.Complete)
				}
			})
		}
	}
}

func TestCatalogAttemptGroupsRepairsByPurpose(t *testing.T) {
	const secret = "group-test"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{
		{Name: entity.CatalogIngest, Ingest: func(context.Context) (entity.CatalogIngestionOutcomes, error) {
			return entity.CatalogIngestionOutcomes{NewCards: 1, ImageRepairs: 3, PendingReview: 2}, nil
		}},
		{Name: entity.CatalogHostImages, Run: func(context.Context) error { return nil }},
	}, secret)
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
	require.NotNil(t, saved)
	assert.Equal(t, "completed-with-warnings", saved.Status)
	assert.Equal(t, map[string]int{"not-started": 3, "completed-with-warnings": 1, "completed": 1}, saved.Summary.StepStatuses)
	assert.Equal(t, new(1), saved.Summary.NewCards)
	assert.Equal(t, new(0), saved.Summary.UpdatedCards)
	assert.Equal(t, new(2), saved.Summary.PendingReview)
	assert.Equal(t, new(int64(3)), saved.Summary.ImageRepairs)
	assert.Equal(t, 1, saved.Summary.WarningGroups)
	assert.Zero(t, saved.Summary.FailureGroups)
	assert.Zero(t, saved.Steps[0].Outcomes.ImageRepairs, "image repairs belong to hosting, not ingestion")
	assert.Equal(t, 1, saved.Steps[0].Outcomes.NewCards)
	require.Len(t, saved.Steps[1].Evidence, 1)
	assert.Equal(t, entity.CatalogIngest, saved.Steps[1].Evidence[0].Origin)
	assert.Equal(t, entity.CatalogReportCount{Name: "Image repairs", Unit: "Cards", Kind: "attempt-change", Value: new(int64(3))}, saved.Steps[1].Evidence[0].Counts[0])
}

func TestCatalogAttemptFinalReportIsVisibleBeforePollingStops(t *testing.T) {
	const secret = "final-report-test"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	savingFinal, releaseFinal := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(releaseFinal) })
	require.NoError(t, api.db.Callback().Update().Before("gorm:update").Register("delay-final-report", func(db *gorm.DB) {
		if attempt, ok := db.Statement.Dest.(*entity.CatalogAttempt); ok && attempt.Complete {
			close(savingFinal)
			<-releaseFinal
		}
	}))
	defer func() { require.NoError(t, api.db.Callback().Update().Remove("delay-final-report")) }()
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }}}, secret)
	defer func() { unblock(); worker.Wait() }()
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	select {
	case <-savingFinal:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach the final report write")
	}
	during := catalogView(t, api, c.bearerHeader, admitted.Run.ID)
	require.NotNil(t, during.Active, "the page must keep polling until final reporting finishes")
	assert.Equal(t, "active", during.Selected.State)
	unblock()
	worker.Wait()
	after := catalogView(t, api, c.bearerHeader, admitted.Run.ID)
	assert.Nil(t, after.Active)
	assert.True(t, after.Selected.Attempt.Complete)
	assert.Equal(t, "completed", after.Selected.Attempt.Status)
}

func TestCatalogStepCheckpointPrecedesReportStall(t *testing.T) {
	const secret = "checkpoint-before-report"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	stalled, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	var paused atomic.Bool
	require.NoError(t, api.db.Callback().Update().Before("gorm:update").Register("stall-step-report", func(db *gorm.DB) {
		if attempt, ok := db.Statement.Dest.(*entity.CatalogAttempt); ok && !attempt.Complete && attempt.Steps[0].FinishedAt != nil && paused.CompareAndSwap(false, true) {
			close(stalled)
			<-release
		}
	}))
	defer func() { require.NoError(t, api.db.Callback().Update().Remove("stall-step-report")) }()
	ctx, cancel := context.WithCancel(t.Context())
	var later atomic.Int32
	worker := catalogrunner.NewWorker(ctx, repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{
		{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }},
		{Name: entity.CatalogHostImages, Run: func(context.Context) error { later.Add(1); return nil }},
	}, secret)
	defer func() { cancel(); unblock(); worker.Wait() }()
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	select {
	case <-stalled:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not reach the step report write")
	}
	cancel()
	saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID)
	require.NotNil(t, saved.Selected)
	assert.Equal(t, entity.CatalogHostImages, saved.Selected.Step, "report storage must not delay an already-computed recovery checkpoint")
	unblock()
	worker.Wait()
	assert.Zero(t, later.Load(), "cancelled work must not start the next catalog operation")
}

func TestCatalogReportReadFailureKeepsCheckpointVisible(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "active", Step: entity.CatalogCollectEmbeddings, DispatchID: uuid.New(), AttemptNumber: 1})
	require.NoError(t, err)
	var outage atomic.Bool
	outage.Store(true)
	require.NoError(t, api.db.Callback().Query().Before("gorm:query").Register("report-read-outage", func(db *gorm.DB) {
		if db.Statement.Table == "catalog_attempts" && outage.Load() {
			db.Error = errors.New("private report storage failure")
		}
	}))
	defer func() { require.NoError(t, api.db.Callback().Query().Remove("report-read-outage")) }()
	view := catalogView(t, api, c.bearerHeader, run.ID)
	require.NotNil(t, view.Active)
	require.NotNil(t, view.Selected)
	assert.Equal(t, entity.CatalogCollectEmbeddings, view.Selected.Step)
	assert.Equal(t, "active", view.Selected.State)
	assert.Nil(t, view.Selected.Attempt)
	assert.NotEmpty(t, view.ReportError)
	assert.NotContains(t, view.ReportError, "private report storage failure")
	outage.Store(false)
	missing := catalogView(t, api, c.bearerHeader, run.ID)
	assert.Nil(t, missing.Selected.Attempt)
	assert.Empty(t, missing.ReportError, "an absent report is not a failed report read")
}

func TestCatalogAttemptReportFencesOwnersAndKeepsLegacyUnknown(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	legacy, err := runs.Insert(t.Context(), entity.CatalogRun{State: "failed", Step: "host-images", Outcomes: entity.CatalogIngestionOutcomes{NewCards: 7}})
	require.NoError(t, err)
	old := catalogView(t, api, c.bearerHeader, legacy.ID)
	assert.Nil(t, old.Selected.Attempt)
	assert.Zero(t, old.Selected.AttemptNumber)
	assert.Equal(t, 7, old.Selected.Outcomes.NewCards)
	legacy.State, legacy.DispatchID = "pending", uuid.New()
	legacy, err = runs.Update(t.Context(), legacy)
	require.NoError(t, err)
	first, err := runs.AcceptDispatch(t.Context(), legacy)
	require.NoError(t, err)
	report := entity.NewCatalogAttempt(first)
	assert.Nil(t, report.Steps[1].AffectedCount, "unknown is not zero")
	report.Steps[1].Status = "running"
	require.NoError(t, runs.SaveAttempt(t.Context(), report))
	inserted, err := runs.FindAttempt(t.Context(), first.DispatchID)
	require.NoError(t, err)
	require.False(t, inserted.CreatedAt.IsZero())
	report.Steps[1].Status = "completed"
	require.NoError(t, runs.SaveAttempt(t.Context(), report))
	updated, err := runs.FindAttempt(t.Context(), first.DispatchID)
	require.NoError(t, err)
	assert.Equal(t, inserted.CreatedAt, updated.CreatedAt, "report updates must preserve creation time")
	assert.True(t, updated.UpdatedAt.After(inserted.UpdatedAt))
	_, err = runs.AcceptDispatch(t.Context(), legacy)
	require.Error(t, err, "a duplicate trigger must not add an attempt")
	first.State = "pending"
	_, err = runs.Update(t.Context(), first)
	require.NoError(t, err)
	require.Error(t, runs.SaveAttempt(t.Context(), report), "pending Restart fences the former owner")
	second, err := runs.AcceptDispatch(t.Context(), first)
	require.NoError(t, err)
	require.Error(t, runs.SaveAttempt(t.Context(), report), "a previous attempt cannot write after Restart")
	require.NoError(t, runs.SaveAttempt(t.Context(), entity.NewCatalogAttempt(second)))
	current, err := runs.FindAttempt(t.Context(), second.DispatchID)
	require.NoError(t, err)
	assert.Equal(t, 2, current.Number)
	preserved, err := runs.FindAttempt(t.Context(), first.DispatchID)
	require.NoError(t, err)
	assert.Equal(t, "completed", preserved.Steps[1].Status)
	assert.False(t, preserved.Complete, "Restart must not invent a terminal outcome for interrupted reporting")
}

func TestCatalogPartialFailuresKeepEmbeddingWarningsAndCheckpoints(t *testing.T) {
	for _, hard := range []bool{false, true} {
		t.Run(fmt.Sprintf("hard=%t", hard), func(t *testing.T) {
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "partial-test"})
			c := api.seedAdminCatalog(t)
			broken := true
			submissions, collections := 0, 0
			worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{
				{Name: "ingest-asia", Run: func(context.Context) error {
					if !broken {
						return nil
					}
					partial := &apperr.CatalogPartialError{Err: errors.New("private source failure")}
					if hard {
						return errors.Join(partial, errors.New("persistence failure"))
					}
					return partial
				}},
				{Name: "submit-embeddings", Run: func(context.Context) error {
					submissions++
					if broken {
						return &apperr.CatalogPartialError{Err: errors.New("private unknown acceptance")}
					}
					return nil
				}},
				{Name: "collect-embeddings", Run: func(context.Context) error { collections++; return nil }},
			}, "partial-test")
			handler = worker.Handler()
			run := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
			require.True(t, run.Admitted)
			worker.Wait()
			failed := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected
			require.Equal(t, "failed", failed.State)
			assert.Equal(t, "ingest-asia", failed.Step)
			assert.NotContains(t, failed.Error, "private")
			if hard {
				assert.Zero(t, submissions)
				assert.Zero(t, collections)
				return
			}
			assert.Contains(t, failed.Error, "Partial failure")
			assert.Contains(t, failed.Error, "another billable job")
			assert.Equal(t, 1, submissions, "unknown acceptance must not automatically resubmit")
			assert.Equal(t, 1, collections, "known jobs still need collection")
			broken = false
			restart := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs/"+run.Run.ID.String()+"/retry")
			require.True(t, restart.Admitted)
			worker.Wait()
			assert.Equal(t, "success", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State)
			assert.Equal(t, 2, submissions, "only explicit Restart retries the uncertain submission")
			assert.Equal(t, 2, collections, "Restart collects newly eligible work and reuses saved provider jobs")
		})
	}
}

func TestCatalogLostTriggerKeepsRestartableRow(t *testing.T) {
	api := catalogTestAPI(t, config.CatalogWorker{URL: "http://127.0.0.1:1", Token: "private-worker-token"})
	token := bearer(api.tokenFor(t, adminEmail))
	run := startCatalogRun(t, api, token, "/admin/catalog-runs")
	assert.False(t, run.Admitted)
	assert.Equal(t, "pending", run.Run.State)
	assert.Equal(t, "ingest-asia", run.Run.Step)
	assert.Contains(t, run.Run.Error, "Restart")
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	_, err := runs.Update(t.Context(), entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: run.Run.ID}, State: "active", Step: "host-images"})
	require.NoError(t, err)
	require.NoError(t, runs.DispatchFailed(t.Context(), dto.CatalogRunDispatch{ID: run.Run.ID, DispatchID: uuid.New()}))
	view := catalogView(t, api, token, run.Run.ID)
	assert.Equal(t, "active", view.Selected.State)
	assert.Empty(t, view.Selected.Error, "an API timeout must not mark accepted work interrupted")
}

func TestCatalogDelayedStartsAndActiveRestart(t *testing.T) {
	type delivery struct {
		ticket      string
		release     func()
		acknowledge func()
		status      chan int
	}
	incoming := make(chan delivery, 8)
	var handler http.Handler
	var deliveries atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		allow, ack := make(chan struct{}), make(chan struct{})
		var once, ackOnce sync.Once
		d := delivery{ticket: r.Header.Get("Idempotency-Key"), release: func() { once.Do(func() { close(allow) }) }, acknowledge: func() { ackOnce.Do(func() { close(ack) }) }, status: make(chan int, 1)}
		n := deliveries.Add(1)
		if n != 3 {
			d.acknowledge()
		}
		incoming <- d
		<-allow
		recorded := httptest.NewRecorder()
		handler.ServeHTTP(recorded, r)
		d.status <- recorded.Code
		<-ack
		w.WriteHeader(recorded.Code)
	}))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "delay-fixture"})
	token := bearer(api.tokenFor(t, adminEmail))
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	var attempts atomic.Int32
	finish := make(chan struct{})
	var finishOnce sync.Once
	defer func() { finishOnce.Do(func() { close(finish) }) }()
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{
		{Name: "ingest-asia", Run: func(context.Context) error { return nil }},
		{Name: "submit-embeddings", Run: func(ctx context.Context) error {
			if attempts.Add(1) > 1 {
				select {
				case <-finish:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return errors.New("unknown acceptance")
		}},
	}, "delay-fixture")
	handler = worker.Handler()
	launch := func(path string) <-chan dto.CatalogRunAdmission {
		result := make(chan dto.CatalogRunAdmission, 1)
		go func() { result <- startCatalogRun(t, api, token, path) }()
		return result
	}
	var received []delivery
	defer func() {
		for _, d := range received {
			d.release()
			d.acknowledge()
		}
	}()
	defer func() { finishOnce.Do(func() { close(finish) }); worker.Wait() }()
	receive := func() delivery { d := <-incoming; received = append(received, d); return d }
	first := launch("/admin/catalog-runs")
	a := receive()
	second := launch("/admin/catalog-runs")
	b := receive()
	assert.Equal(t, a.ticket, b.ticket, "pending deliveries must share one admission")
	a.release()
	initial := <-first
	require.True(t, initial.Admitted)
	worker.Wait()
	b.release()
	assert.Equal(t, http.StatusConflict, <-b.status)
	duplicate := <-second
	assert.False(t, duplicate.Admitted)
	assert.Equal(t, initial.Run.ID, duplicate.Run.ID)
	assert.Equal(t, int32(1), attempts.Load(), "delayed Start cannot retry failure")
	restart := launch("/admin/catalog-runs/" + initial.Run.ID.String() + "/retry")
	c := receive()
	staleRequest := httptest.NewRequest(http.MethodPost, "/internal/catalog-runs/"+initial.Run.ID.String()+"/start", nil)
	staleRequest.Header.Set("Authorization", "Bearer delay-fixture")
	staleRequest.Header.Set("Idempotency-Key", a.ticket)
	staleResponse := httptest.NewRecorder()
	handler.ServeHTTP(staleResponse, staleRequest)
	assert.Equal(t, http.StatusConflict, staleResponse.Code, "an old marker cannot consume the pending Restart ticket")
	delayed := launch("/admin/catalog-runs/" + initial.Run.ID.String() + "/retry")
	d := receive()
	assert.NotEqual(t, a.ticket, c.ticket)
	assert.Equal(t, c.ticket, d.ticket)
	c.release()
	require.Equal(t, http.StatusAccepted, <-c.status)
	live := catalogView(t, api, token, initial.Run.ID).Selected
	require.Equal(t, "active", live.State)
	require.Equal(t, "submit-embeddings", live.Step)
	assert.False(t, startCatalogRun(t, api, token, "/admin/catalog-runs").Admitted)
	assert.False(t, startCatalogRun(t, api, token, "/admin/catalog-runs/"+initial.Run.ID.String()+"/retry").Admitted)
	assert.Equal(t, int32(4), deliveries.Load(), "live Start/Restart must not dispatch the future ticket")
	// This is a real lost acknowledgement: the API's bounded client times out while work still owns the lock.
	timedOut := <-restart
	assert.False(t, timedOut.Admitted)
	afterTimeout := catalogView(t, api, token, initial.Run.ID).Selected
	assert.Equal(t, "active", afterTimeout.State)
	assert.Equal(t, "submit-embeddings", afterTimeout.Step)
	assert.Empty(t, afterTimeout.Error)
	c.acknowledge()
	finishOnce.Do(func() { close(finish) })
	worker.Wait()
	d.release()
	assert.Equal(t, http.StatusConflict, <-d.status, "delayed request stays consumed after the restarted attempt fails")
	assert.False(t, (<-delayed).Admitted)
	assert.Equal(t, int32(2), attempts.Load())
}

func TestCatalogRunBlocksManualCommands(t *testing.T) {
	api := catalogTestAPI(t)
	token := bearer(api.tokenFor(t, adminEmail))
	startCatalogRun(t, api, token, "/admin/catalog-runs")
	ingester := pokemonasia.NewIngester(api.db, api.store, 0)
	_, err := ingester.HostMissingImages(t.Context(), "")
	require.Error(t, err)
	_, err = ingester.Run(t.Context(), "", "")
	require.Error(t, err)
	_, err = ingester.SyncExpansionSets(t.Context(), "", "")
	require.Error(t, err)
	_, err = ingester.CleanupStaleRarities(t.Context())
	require.Error(t, err)
	for _, apply := range []bool{false, true} {
		_, err = tcgcollector.NewIngester(api.db, api.store, mocks.NewMockPageSource(t)).Run(t.Context(), tcgcollector.Options{Apply: apply})
		require.Error(t, err)
	}
}

func TestCatalogExecutionReleaseAndCheckpointOwnership(t *testing.T) {
	api := catalogTestAPI(t)
	pool, err := api.db.DB()
	require.NoError(t, err)
	before := pool.Stats().InUse
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	for range 3 {
		ctx, release, err := runs.AcquireExecution(t.Context())
		require.NoError(t, err)
		assert.NoError(t, ctx.Err())
		require.NoError(t, runs.WithManualHosting(ctx, func(nested context.Context) error {
			assert.Same(t, ctx, nested)
			return runs.WithManualHosting(nested, func(inner context.Context) error { return inner.Err() })
		}))
		assert.NoError(t, ctx.Err(), "normal nested work must keep ownership")
		var pid int
		require.NoError(t, api.db.Raw("SELECT l.pid FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid WHERE a.datname=current_database() AND l.locktype='advisory' AND l.classid=0 AND l.objid=78203021 AND l.granted").Scan(&pid).Error)
		require.Positive(t, pid)
		release()
		var healthy bool
		require.NoError(t, api.db.Raw("SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE pid=? AND datname=current_database())", pid).Scan(&healthy).Error)
		assert.True(t, healthy, "normal watcher cancellation must leave the unlocked session reusable")
		release()
		assert.ErrorIs(t, ctx.Err(), context.Canceled)
		assert.Equal(t, before, pool.Stats().InUse, "release must join the watcher and return its reserved connection")
		called := false
		assert.ErrorIs(t, runs.WithManualHosting(ctx, func(context.Context) error { called = true; return nil }), context.Canceled)
		assert.False(t, called, "a released marker must never bypass admission")
	}
	parent, cancel := context.WithCancel(t.Context())
	owned, release, err := runs.AcquireExecution(parent)
	require.NoError(t, err)
	cancel()
	<-owned.Done()
	release()
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "active", Step: "submit-embeddings"})
	require.NoError(t, err)
	token := bearer(api.tokenFor(t, adminEmail))
	assert.False(t, startCatalogRun(t, api, token, "/admin/catalog-runs").Admitted)
	legacy := startCatalogRun(t, api, token, "/admin/catalog-runs/"+run.ID.String()+"/retry")
	assert.Equal(t, run.ID, legacy.Run.ID)
	assert.Equal(t, "submit-embeddings", legacy.Run.Step)
	require.NoError(t, api.db.First(&run, "id=?", run.ID).Error)
	assert.NotEqual(t, uuid.Nil, run.DispatchID, "legacy rows require an explicit Restart to mint their first ticket")
	run.State, run.SafeError = "active", ""
	_, err = runs.Update(t.Context(), run)
	require.NoError(t, err)
	stale := run
	run.DispatchID = uuid.New()
	_, err = runs.Update(t.Context(), run)
	require.NoError(t, err)
	stale.State = "failed"
	require.Error(t, runs.SaveCheckpoint(t.Context(), stale), "an old owner cannot replace a new execution checkpoint")
	require.NoError(t, runs.SaveCheckpoint(t.Context(), run))
	run.State = "pending"
	_, err = runs.Update(t.Context(), run)
	require.NoError(t, err)
	require.Error(t, runs.SaveCheckpoint(t.Context(), run), "a pending explicit Restart also fences the former owner")
	require.NoError(t, runs.DispatchFailed(t.Context(), dto.CatalogRunDispatch{ID: run.ID, DispatchID: stale.DispatchID}))
	var saved entity.CatalogRun
	require.NoError(t, api.db.First(&saved, "id=?", run.ID).Error)
	assert.Empty(t, saved.SafeError, "a delayed old transport error cannot alter the pending Restart")
	require.NoError(t, runs.DispatchFailed(t.Context(), dto.CatalogRunDispatch{ID: run.ID, DispatchID: run.DispatchID}))
	require.NoError(t, api.db.First(&saved, "id=?", run.ID).Error)
	assert.Contains(t, saved.SafeError, "Restart")
}

func TestCatalogWorkerCancellationNoBootResumeAndIdleSQL(t *testing.T) {
	api := catalogTestAPI(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	run, err := runs.Insert(t.Context(), entity.CatalogRun{State: "pending", Step: "ingest-asia", DispatchID: uuid.New()})
	require.NoError(t, err)
	var queries atomic.Int32
	countSQL := func(*gorm.DB) { queries.Add(1) }
	require.NoError(t, api.db.Callback().Query().Before("gorm:query").Register("count-catalog-idle", countSQL))
	require.NoError(t, api.db.Callback().Raw().Before("gorm:raw").Register("count-catalog-idle", countSQL))
	require.NoError(t, api.db.Callback().Row().Before("gorm:row").Register("count-catalog-idle", countSQL))
	require.NoError(t, api.db.Callback().Create().Before("gorm:create").Register("count-catalog-idle", countSQL))
	require.NoError(t, api.db.Callback().Update().Before("gorm:update").Register("count-catalog-idle", countSQL))
	require.NoError(t, api.db.Callback().Delete().Before("gorm:delete").Register("count-catalog-idle", countSQL))
	defer func() {
		require.NoError(t, api.db.Callback().Query().Remove("count-catalog-idle"))
		require.NoError(t, api.db.Callback().Raw().Remove("count-catalog-idle"))
		require.NoError(t, api.db.Callback().Row().Remove("count-catalog-idle"))
		require.NoError(t, api.db.Callback().Create().Remove("count-catalog-idle"))
		require.NoError(t, api.db.Callback().Update().Remove("count-catalog-idle"))
		require.NoError(t, api.db.Callback().Delete().Remove("count-catalog-idle"))
	}()
	entered := make(chan context.Context, 1)
	process, cancel := context.WithCancel(t.Context())
	worker := catalogrunner.NewWorker(process, runs, []catalogrunner.Step{{Name: "ingest-asia", Run: func(ctx context.Context) error { entered <- ctx; <-ctx.Done(); return ctx.Err() }}}, "secret")
	handler := worker.Handler()
	before := queries.Load()
	time.Sleep(2 * time.Second)
	health := httptest.NewRecorder()
	handler.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Equal(t, http.StatusOK, health.Code)
	assert.Equal(t, before, queries.Load(), "boot and idle health checks must not query saved work")
	requestCtx, requestCancel := context.WithCancel(t.Context())
	request := httptest.NewRequest(http.MethodPost, "/internal/catalog-runs/"+run.ID.String()+"/start", nil).WithContext(requestCtx)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Idempotency-Key", run.DispatchID.String())
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	assert.Equal(t, http.StatusAccepted, recorder.Code)
	requestCancel()
	executionCtx := <-entered
	assert.NoError(t, executionCtx.Err(), "accepted work must outlive HTTP cancellation")
	cancel()
	worker.Wait()
	var saved entity.CatalogRun
	require.NoError(t, api.db.First(&saved, "id = ?", run.ID).Error)
	assert.Equal(t, "failed", saved.State)
	assert.Equal(t, "ingest-asia", saved.Step)
	// A fresh handler remains idle even with a failed run. Only a new trigger restarts it.
	var calls atomic.Int32
	replacement := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: "ingest-asia", Run: func(context.Context) error { calls.Add(1); return nil }}}, "secret")
	replacement.Handler().ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/health", nil))
	assert.Zero(t, calls.Load())
	request = httptest.NewRequest(http.MethodPost, "/internal/catalog-runs/"+run.ID.String()+"/start", nil)
	request.Header.Set("Authorization", "Bearer secret")
	request.Header.Set("Idempotency-Key", run.DispatchID.String())
	replayed := httptest.NewRecorder()
	replacement.Handler().ServeHTTP(replayed, request)
	replacement.Wait()
	assert.Equal(t, http.StatusConflict, replayed.Code)
	assert.Zero(t, calls.Load(), "a new process must not replay a consumed request")
}
