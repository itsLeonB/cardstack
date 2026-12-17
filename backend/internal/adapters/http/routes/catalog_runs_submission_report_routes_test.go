package routes

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogSubmissionReportSeparatesCardsInputsAndJobs(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "submission-report"})
	c := api.seedAdminCatalog(t)
	first := seedCatalogCard(t, api, c, "first", "cards/first")
	second := seedCatalogCard(t, api, c, "second", "cards/second")
	broken := seedCatalogCard(t, api, c, "broken", "cards/broken")
	seedCatalogCard(t, api, c, "missing", "")
	staging := seedCatalogCard(t, api, c, "staging", "")
	require.NoError(t, api.db.WithContext(t.Context()).Model(&staging).Updates(map[string]any{"image_key": "cards/" + staging.ID.String(), "image_upload_pending": true}).Error)
	embedded := seedCatalogCard(t, api, c, "embedded", "cards/embedded")
	known := seedCatalogCard(t, api, c, "known", "cards/known")
	knownToo := seedCatalogCard(t, api, c, "known-too", "cards/known-too")
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	vector := make([]float32, embedding.Dimensions)
	vector[0] = 1
	require.NoError(t, repo.Upsert(t.Context(), []entity.CardEmbedding{{CardID: embedded.ID, Model: api.model, Source: "catalog", Embedding: pgvector.NewVector(vector)}}))
	require.NoError(t, repo.CreateBatch(t.Context(), &entity.EmbeddingBatch{JobName: "batches/known", Model: api.model, Source: "catalog", State: entity.EmbeddingBatchSubmitted, ImageVersions: map[string]string{known.ID.String(): "", knownToo.ID.String(): ""}}, []uuid.UUID{known.ID, knownToo.ID}))
	provider := mocks.NewMockBatchEmbedder(t)
	images := mocks.NewMockImageFetcher(t)
	for _, card := range []entity.Card{first, second} {
		images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/"+card.ImageKey).Return("image/png", catalogPNG, nil).Once()
	}
	images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/"+broken.ImageKey).Return("", nil, errors.New("private image failure")).Once()
	provider.EXPECT().Prepare(mock.Anything, mock.Anything).Return("files/input", nil).Once()
	provider.EXPECT().Submit(mock.Anything, mock.Anything).Return("batches/new", nil).Once()
	job := service.NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://fixture-images.test"), api.model)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }}, catalogrunner.EmbeddingSteps(job)[0]}, "submission-report")
	handler = worker.Handler()
	admission := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	for read := 0; read < 2; read++ {
		saved := catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected.Attempt
		require.NotNil(t, saved)
		require.Len(t, saved.Steps[3].Evidence, 1)
		counts := map[string]entity.CatalogReportCount{}
		for _, count := range saved.Steps[3].Evidence[0].Counts {
			counts[count.Name] = count
		}
		for name, want := range map[string]int64{"Cards checked": 8, "Cards without usable images": 2, "Cards already embedded": 1, "Eligible Cards": 3, "Prepared input images": 2, "Confirmed submitted inputs": 2, "Confirmed new provider jobs": 1, "Reused provider jobs": 1, "Failed image preparations": 1, "Failed provider submissions": 0, "Unknown provider acceptance": 0} {
			count, ok := counts[name]
			require.True(t, ok, "missing report count: %s", name)
			require.NotNil(t, count.Value, name)
			assert.Equal(t, want, *count.Value, name)
		}
		assert.Equal(t, "Cards", counts["Eligible Cards"].Unit)
		assert.Equal(t, "images", counts["Prepared input images"].Unit)
		assert.Equal(t, "jobs", counts["Reused provider jobs"].Unit)
		assert.Equal(t, "partially-failed", saved.Steps[3].Status)
	}
}

func TestCatalogSubmissionReportKeepsRejectionSeparateFromUnknownAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name              string
		failure           error
		rejected, unknown int64
		job               string
		unsaved           int64
		saveRejected      bool
	}{
		{"rejected", &embedding.SubmissionError{Rejected: true, Cause: errors.New("private refusal")}, 1, 0, "", 0, false},
		{"lost response", &embedding.SubmissionError{Cause: errors.New("private timeout")}, 0, 1, "", 0, false},
		{"missing job ID", nil, 0, 1, "", 0, false},
		{"accepted job ID not saved", nil, 0, 0, "batches/accepted", 1, false},
		{"rejected outcome not saved", &embedding.SubmissionError{Rejected: true, Cause: errors.New("private refusal")}, 1, 0, "", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "submission-outcome"})
			c := api.seedAdminCatalog(t)
			seedCatalogCard(t, api, c, "pending", "cards/pending")
			repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
			provider := mocks.NewMockBatchEmbedder(t)
			images := mocks.NewMockImageFetcher(t)
			images.EXPECT().Fetch(mock.Anything, "https://fixture-images.test/cards/pending").Return("image/png", catalogPNG, nil).Once()
			provider.EXPECT().Prepare(mock.Anything, mock.Anything).Return("files/input", nil).Once()
			provider.EXPECT().Submit(mock.Anything, mock.Anything).Return(tc.job, tc.failure).Once()
			if tc.unsaved > 0 || tc.saveRejected {
				repo = &acceptedJobSaveFailureRepository{EmbeddingRepository: repo, jobName: tc.job}
			}
			job := service.NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://fixture-images.test"), api.model)
			runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
			worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }}, catalogrunner.EmbeddingSteps(job)[0]}, "submission-outcome")
			handler = worker.Handler()
			admission := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
			worker.Wait()
			preview := restartPreview(t, api, c.bearerHeader, admission.Run.ID)
			assert.Equal(t, tc.unknown > 0 || tc.unsaved > 0 || tc.saveRejected, preview.RequiresConfirmation)
			for read := 0; read < 2; read++ {
				saved := catalogView(t, api, c.bearerHeader, admission.Run.ID).Selected.Attempt
				require.NotNil(t, saved)
				report := saved.Steps[3]
				require.Len(t, report.Evidence, 1)
				counts := map[string]int64{}
				for _, count := range report.Evidence[0].Counts {
					if count.Value != nil {
						counts[count.Name] = *count.Value
					}
				}
				assert.Equal(t, tc.rejected, counts["Failed provider submissions"])
				assert.Equal(t, tc.unknown, counts["Unknown provider acceptance"])
				assert.Equal(t, tc.unsaved, counts["Accepted provider jobs not saved"])
				assert.Equal(t, tc.unsaved, counts["Confirmed new provider jobs"])
				assert.Equal(t, int64(1), counts["Prepared input images"])
				require.Len(t, report.Failures, 1)
				assert.Equal(t, report.Failures[0].Reason+" "+report.Failures[0].Action, report.Error)
				assert.Equal(t, tc.unknown > 0 || tc.unsaved > 0, strings.Contains(report.Failures[0].Action, "duplicate charges"))
				assert.NotContains(t, report.Error, "private")
				if tc.unsaved > 0 {
					assert.Contains(t, report.Error, "job ID could not be saved")
				} else if tc.unknown > 0 {
					assert.Contains(t, report.Error, "another billable job")
				} else {
					assert.Contains(t, report.Error, "rejected")
				}
			}
		})
	}
}

type acceptedJobSaveFailureRepository struct {
	repository.EmbeddingRepository
	jobName string
}

func (r *acceptedJobSaveFailureRepository) SaveIntent(ctx context.Context, batch entity.EmbeddingBatch) error {
	if batch.JobName == r.jobName {
		return errors.New("private storage outage")
	}
	return r.EmbeddingRepository.SaveIntent(ctx, batch)
}
