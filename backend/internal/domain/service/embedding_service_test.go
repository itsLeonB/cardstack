package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestEmbeddingCollectionWaitingProgress(t *testing.T) {
	for _, deferred := range []bool{false, true} {
		for _, tc := range []struct {
			name     string
			versions map[string]string
			unknown  bool
		}{
			{"known", map[string]string{"card": "version"}, false},
			{"nil manifest", nil, true},
			{"empty manifest", map[string]string{}, true},
		} {
			name := "running/" + tc.name
			if deferred {
				name = "deferred/" + tc.name
			}
			t.Run(name, func(t *testing.T) {
				repo := mocks.NewMockEmbeddingRepository(t)
				provider := mocks.NewMockBatchEmbedder(t)
				batch := entity.EmbeddingBatch{JobName: "batches/waiting", ImageVersions: tc.versions}
				if deferred {
					batch.NextCheckAt = new(time.Now().Add(time.Hour))
				} else {
					provider.EXPECT().Collect(mock.Anything, batch.JobName).Return(embedding.Outcome{Status: embedding.JobRunning, CheckAfter: time.Hour}, nil).Once()
					repo.EXPECT().SaveCollection(mock.Anything, mock.Anything).Return(nil).Once()
				}
				repo.EXPECT().WithSubmissionAdmission(mock.Anything, mock.Anything).RunAndReturn(func(ctx context.Context, run func(context.Context) error) error { return run(ctx) }).Once()
				repo.EXPECT().ListSubmittedBatches(mock.Anything).Return([]entity.EmbeddingBatch{batch}, nil).Once()
				var progress catalogprogress.Update
				ctx := catalogprogress.WithReporter(t.Context(), func(update catalogprogress.Update) { progress = update })
				job := NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://images.test"), "model")

				summary, err := job.CollectBatches(ctx)

				require.NoError(t, err)
				assert.Equal(t, tc.unknown, summary.AwaitingUnknown)
				assert.Equal(t, len(tc.versions), summary.Awaiting)
				assert.Equal(t, 1, summary.Running)
				assert.Positive(t, summary.CheckAfter)
				assert.Equal(t, "Check embedding jobs", progress.Operation)
				assert.Equal(t, int64(1), progress.Processed)
				require.NotNil(t, progress.Total)
				assert.Equal(t, int64(1), *progress.Total)
			})
		}
	}
}

func TestEmbeddingCollectionUnknownAwaitingKeepsCompletedChanges(t *testing.T) {
	for _, mode := range []string{"read failure", "save failure", "cancelled", "quota", "deferred read failure"} {
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			repo := mocks.NewMockEmbeddingRepository(t)
			provider := mocks.NewMockBatchEmbedder(t)
			completed := entity.EmbeddingBatch{JobName: "batches/completed", Outcomes: map[string]string{"card": "success"}}
			unread := entity.EmbeddingBatch{JobName: "batches/unread", ImageVersions: map[string]string{"other": "version"}}
			batches := []entity.EmbeddingBatch{completed, unread, {JobName: "batches/unexamined", ImageVersions: map[string]string{"last": "version"}}}
			if mode == "deferred read failure" {
				batches[1].CollectionError = "Provider job could not be read."
				batches[1].NextCheckAt = new(time.Now().Add(time.Hour))
				batches = batches[:2]
			}
			repo.EXPECT().WithSubmissionAdmission(mock.Anything, mock.Anything).RunAndReturn(func(ctx context.Context, run func(context.Context) error) error { return run(ctx) }).Once()
			repo.EXPECT().ListSubmittedBatches(mock.Anything).Return(batches, nil).Once()
			repo.EXPECT().SaveCollection(mock.Anything, mock.MatchedBy(func(batch entity.EmbeddingBatch) bool { return batch.JobName == completed.JobName })).Run(func(context.Context, entity.EmbeddingBatch) {
				if mode == "cancelled" {
					cancel()
				}
			}).Return(nil).Once()
			switch mode {
			case "read failure":
				provider.EXPECT().Collect(mock.Anything, unread.JobName).Return(embedding.Outcome{}, errors.New("read failed")).Once()
				repo.EXPECT().SaveCollection(mock.Anything, mock.Anything).Return(nil).Once()
				provider.EXPECT().Collect(mock.Anything, "batches/unexamined").Return(embedding.Outcome{Status: embedding.JobRunning}, nil).Once()
				repo.EXPECT().SaveCollection(mock.Anything, mock.Anything).Return(nil).Once()
			case "save failure":
				provider.EXPECT().Collect(mock.Anything, unread.JobName).Return(embedding.Outcome{Status: embedding.JobRunning}, nil).Once()
				repo.EXPECT().SaveCollection(mock.Anything, mock.Anything).Return(errors.New("save failed")).Once()
			case "quota":
				provider.EXPECT().Collect(mock.Anything, unread.JobName).Return(embedding.Outcome{}, &embedding.CollectionError{RateLimited: true, RetryAfter: time.Minute}).Once()
				repo.EXPECT().DeferCollections(mock.Anything, mock.Anything, mock.Anything).Return(nil).Once()
			}
			job := NewEmbeddingService(repo, provider, mocks.NewMockImageFetcher(t), mapper.NewImageHost("https://images.test"), "model")

			summary, err := job.CollectBatches(ctx)

			if mode == "save failure" || mode == "cancelled" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			assert.True(t, summary.AwaitingUnknown)
			assert.True(t, summary.CountsAvailable)
			assert.Equal(t, 1, summary.CompletedJobs)
			assert.Equal(t, 1, summary.Collected)
			assert.Equal(t, 1, summary.Embedded)
		})
	}
}

func TestEmbeddingSubmissionRejectedGuidance(t *testing.T) {
	repo := mocks.NewMockEmbeddingRepository(t)
	provider := mocks.NewMockBatchEmbedder(t)
	images := mocks.NewMockImageFetcher(t)
	card := entity.Card{BaseEntity: baseEntity(uuid.New()), ImageKey: "card.webp", ImageVersion: "version"}
	repo.EXPECT().WithSubmissionAdmission(mock.Anything, mock.Anything).RunAndReturn(func(ctx context.Context, run func(context.Context) error) error { return run(ctx) }).Once()
	repo.EXPECT().ReleaseUnknownSubmissions(mock.Anything).Return(nil).Once()
	repo.EXPECT().CountEmbeddingStates(mock.Anything, "model", "catalog", "").Return(repository.EmbeddingStates{Total: 1}, nil).Once()
	repo.EXPECT().ListPendingCards(mock.Anything, "model", "catalog", "").Return([]entity.Card{card}, nil).Once()
	images.EXPECT().Fetch(mock.Anything, mock.Anything).Return("image/webp", []byte("image"), nil).Once()
	provider.EXPECT().Prepare(mock.Anything, mock.Anything).Return("inputs/prepared", nil).Once()
	repo.EXPECT().ClaimIntent(mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Once()
	provider.EXPECT().Submit(mock.Anything, mock.Anything).Return("", &embedding.SubmissionError{Rejected: true, Cause: errors.New("private quota detail")}).Once()
	repo.EXPECT().SaveIntent(mock.Anything, mock.MatchedBy(func(batch entity.EmbeddingBatch) bool {
		return batch.State == entity.EmbeddingBatchFailed && batch.JobName == ""
	})).Return(nil).Once()
	job := NewEmbeddingService(repo, provider, images, mapper.NewImageHost("https://images.test"), "model")

	summary, err := job.SubmitCatalog(t.Context(), dto.SubmitCatalogRequest{})

	require.Error(t, err)
	assert.True(t, apperr.IsCatalogPartial(err))
	assert.Equal(t, 1, summary.Rejected)
	assert.Zero(t, summary.Unknown)
	for _, advice := range []string{"Wait", "quota", "provider access", "inputs", "Restart"} {
		assert.Contains(t, err.Error(), advice)
	}
	assert.NotContains(t, err.Error(), "private quota detail")
}
