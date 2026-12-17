package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/ungerr"
)

// embeddingBatchSize is how many cards one provider batch job embeds. The job
// reads a file, so the limit is the upload's, not the 20 MB inline one; the
// images of a batch are held in memory while it is built.
const embeddingBatchSize = 500

// catalogSource names the image that catalog embeddings come from.
const catalogSource = "catalog"

// EmbeddingService submits the catalog's card images for batch embedding and
// collects the batches that have finished.
type EmbeddingService interface {
	SubmitCatalog(ctx context.Context, req dto.SubmitCatalogRequest) (dto.SubmitCatalogSummary, error)
	CollectBatches(ctx context.Context) (dto.CollectBatchesSummary, error)
}

type embeddingService struct {
	repo      repository.EmbeddingRepository
	embedder  embedding.BatchEmbedder
	images    embedding.ImageFetcher
	imageHost mapper.ImageHost
	model     string
}

func NewEmbeddingService(repo repository.EmbeddingRepository, embedder embedding.BatchEmbedder, images embedding.ImageFetcher, imageHost mapper.ImageHost, model string) EmbeddingService {
	return &embeddingService{repo: repo, embedder: embedder, images: images, imageHost: imageHost, model: model}
}

func (s *embeddingService) SubmitCatalog(ctx context.Context, req dto.SubmitCatalogRequest) (dto.SubmitCatalogSummary, error) {
	started := time.Now()
	var summary dto.SubmitCatalogSummary
	err := s.repo.WithSubmissionAdmission(ctx, func(ctx context.Context) error {
		// Only an explicit command/Restart reaches this boundary. Unknown creates are never replayed in a loop.
		if err := s.repo.ReleaseUnknownSubmissions(ctx); err != nil {
			return err
		}
		states, err := s.repo.CountEmbeddingStates(ctx, s.model, catalogSource, req.Set)
		if err != nil {
			return err
		}
		summary.CountsAvailable = true
		summary.ReusedJobs = states.ReusedJobs
		summary.Total, summary.NoImage, summary.AlreadyEmbedded, summary.InFlight = states.Total, states.NoImage, states.Embedded, states.InFlight
		pending, err := s.repo.ListPendingCards(ctx, s.model, catalogSource, req.Set)
		if err != nil {
			return err
		}
		catalogprogress.Record(ctx, "Prepare embedding images", 0, new(int64(len(pending))), "Cards")
		summary.Eligible = new(int64(len(pending)))
		for start := 0; start < len(pending); start += embeddingBatchSize {
			cards := pending[start:min(start+embeddingBatchSize, len(pending))]
			images := make([]embedding.Image, 0, len(cards))
			prepared := make([]entity.Card, 0, len(cards))
			record := entity.EmbeddingBatch{Model: s.model, Source: catalogSource, State: "uncertain", Correlation: "catalog-" + uuid.NewString(), ImageVersions: map[string]string{}, Manifest: map[string]entity.EmbeddingBatchImage{}}
			for i, card := range cards {
				if err := ctx.Err(); err != nil {
					return err
				}
				mime, data, err := s.images.Fetch(ctx, s.imageHost.URL(card.ImageKey))
				catalogprogress.Record(ctx, "Prepare embedding images", int64(start+i+1), new(int64(len(pending))), "Cards")
				if err != nil {
					logger.Errorf("Card %s: preparing embedding image failed: %v", card.ID, err)
					summary.Failed++
					continue
				}
				images = append(images, embedding.Image{Key: card.ID.String(), MIMEType: mime, Data: data})
				summary.Prepared++
				prepared = append(prepared, card)
				record.ImageVersions[card.ID.String()] = card.ImageVersion
				record.Manifest[card.ID.String()] = entity.EmbeddingBatchImage{Key: card.ImageKey, Version: card.ImageVersion, Owner: card.UpdatedBy, EditRevision: card.ImageEditRevision}
				logger.Infof("[%d/%d] Card %s prepared for embedding", start+i+1, len(pending), card.ID)
			}
			if len(images) == 0 {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			catalogprogress.Record(ctx, "Submit embedding job", int64(summary.Batches), nil, "jobs")
			input, err := s.embedder.Prepare(ctx, images)
			if err != nil {
				return &apperr.CatalogPartialError{Err: err}
			}
			record.InputName = input
			claimed, err := s.repo.ClaimIntent(ctx, &record, prepared)
			if err != nil {
				return err
			}
			if !claimed {
				return ungerr.Unknown("Embedding inputs changed during preparation. Restart to submit eligible current images; no provider job was created for this batch.")
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			job, err := s.embedder.Submit(ctx, embedding.Submission{Correlation: record.Correlation, InputName: input})
			if err != nil || job == "" {
				cause := err
				rejected := false
				if failure, ok := errors.AsType[*embedding.SubmissionError](err); ok {
					rejected = failure.Rejected
					if failure.Cause != nil {
						cause = failure.Cause
					}
				}
				logger.Errorf("embedding batch %s: creation failed or returned no job ID: %v", record.ID, cause)
				if rejected {
					summary.Rejected++
					record.State = entity.EmbeddingBatchFailed
					if saveErr := s.repo.SaveIntent(ctx, record); saveErr != nil {
						return saveErr
					}
					return &apperr.CatalogPartialError{Err: ungerr.Unknown("Embedding submission was rejected. Wait for quota to reset or increase quota, or fix provider access or inputs before manual Restart; known jobs will be reused.")}
				}
				summary.Unknown++
				return &apperr.CatalogPartialError{Err: ungerr.Unknown("Embedding acceptance is unknown. Manual Restart may create another billable job; known jobs will be reused.")}
			}
			summary.Submitted += len(images)
			summary.Batches++
			record.JobName, record.State = job, entity.EmbeddingBatchSubmitted
			if err := s.repo.SaveIntent(ctx, record); err != nil {
				summary.UnsavedJobs++
				return err
			}
		}
		return nil
	})
	return s.finishSubmit(summary, started), err
}

func (s *embeddingService) finishSubmit(summary dto.SubmitCatalogSummary, started time.Time) dto.SubmitCatalogSummary {
	summary.Elapsed = time.Since(started)
	logger.Infof(
		"submitted in %s: %d card(s) in %d batch(es), %d failed; skipped %d (%d no hosted image, %d already embedded, %d in an outstanding batch)",
		summary.Elapsed, summary.Submitted, summary.Batches, summary.Failed,
		summary.NoImage+summary.AlreadyEmbedded+summary.InFlight, summary.NoImage, summary.AlreadyEmbedded, summary.InFlight,
	)
	return summary
}

func (s *embeddingService) CollectBatches(ctx context.Context) (dto.CollectBatchesSummary, error) {
	started := time.Now()
	var summary dto.CollectBatchesSummary
	err := s.repo.WithSubmissionAdmission(ctx, func(ctx context.Context) error {
		batches, err := s.repo.ListSubmittedBatches(ctx)
		if err != nil {
			return err
		}
		summary.CountsAvailable = true
		summary.Batches = len(batches)
		catalogprogress.Record(ctx, "Check embedding jobs", 0, new(int64(len(batches))), "jobs")
		for i, batch := range batches {
			if err := ctx.Err(); err != nil {
				summary.AwaitingUnknown = true
				return ungerr.Wrap(err, "collecting interrupted")
			}
			if batch.NextCheckAt != nil && batch.NextCheckAt.After(time.Now()) {
				summary.Running++
				summary.Awaiting += len(batch.ImageVersions)
				summary.AwaitingUnknown = summary.AwaitingUnknown || len(batch.ImageVersions) == 0 || batch.CollectionError != ""
				wait := time.Until(*batch.NextCheckAt)
				if summary.CheckAfter == 0 || wait < summary.CheckAfter {
					summary.CheckAfter = wait
				}
			} else if err := s.collectBatch(ctx, batch, fmt.Sprintf("[%d/%d]", i+1, len(batches)), &summary); err != nil {
				summary.AwaitingUnknown = true
				return err
			}
			catalogprogress.Record(ctx, "Check embedding jobs", int64(i+1), new(int64(len(batches))), "jobs")
			if summary.ProviderRetryAt != nil {
				break
			}
		}
		return nil
	})
	return s.finishCollect(summary, started), err
}

// collectBatch retains known jobs until an explicit terminal provider outcome.
func (s *embeddingService) collectBatch(ctx context.Context, batch entity.EmbeddingBatch, position string, summary *dto.CollectBatchesSummary) error {
	// A committed receipt makes recovery independent of result-file retention.
	if len(batch.Outcomes) > 0 {
		summary.CompletedJobs++
		return s.finishBatch(ctx, batch, summary)
	}
	outcome, err := s.embedder.Collect(ctx, batch.JobName)
	if err != nil {
		summary.AwaitingUnknown = true
		batch.CollectionAttempts = min(batch.CollectionAttempts+1, 5)
		batch.CollectionError = "Provider job could not be read. The known job still blocks another submission."
		batch.NextCheckAt = nil
		delay := time.Second << (batch.CollectionAttempts - 1)
		permanent := false
		rateLimited := false
		if failure, ok := errors.AsType[*embedding.CollectionError](err); ok {
			delay = max(delay, failure.RetryAfter)
			permanent = failure.Permanent
			rateLimited = failure.RateLimited
			if rateLimited && failure.RetryAfter <= 0 {
				delay = max(delay, time.Minute)
			}
		}
		if rateLimited || (!permanent && batch.CollectionAttempts < 5) {
			next := time.Now().Add(delay)
			batch.NextCheckAt = &next
		}
		if rateLimited {
			next := time.Now().Add(delay)
			summary.ProviderRetryAt = &next
		}
		if summary.ProviderRetryAt != nil {
			summary.Failed++
			return s.repo.DeferCollections(ctx, batch, *summary.ProviderRetryAt)
		}
		summary.Failed++
		logger.Errorf("%s embedding collection could not read the known job: %v", position, err)
		return s.repo.SaveCollection(ctx, batch)
	}
	batch.CollectionError = ""
	batch.NextCheckAt = nil
	switch outcome.Status {
	case embedding.JobRunning:
		next := time.Now().Add(outcome.CheckAfter)
		if outcome.CheckAfter <= 0 {
			next = time.Now().Add(time.Minute)
		}
		batch.NextCheckAt = &next
		if wait := time.Until(next); summary.CheckAfter == 0 || wait < summary.CheckAfter {
			summary.CheckAfter = wait
		}
		summary.Running++
		summary.Awaiting += len(batch.ImageVersions)
		summary.AwaitingUnknown = summary.AwaitingUnknown || len(batch.ImageVersions) == 0
		logger.Infof("%s embedding provider job is running", position)
		return s.repo.SaveCollection(ctx, batch)
	case embedding.JobFailed:
		ids, err := s.repo.ListBatchCardIDs(ctx, batch.ID)
		if err != nil {
			return err
		}
		batch.Outcomes = make(map[string]string, len(ids))
		for _, id := range ids {
			batch.Outcomes[id.String()] = "failed"
		}
		batch.State = entity.EmbeddingBatchFailed
		batch.CollectionError = "Provider job failed, was cancelled, or expired. A new run can submit eligible current images."
		summary.FailedBatches++
		logger.Warnf("%s embedding provider job stopped without results", position)
		return s.repo.SaveCollection(ctx, batch)
	case embedding.JobSucceeded:
		summary.CompletedJobs++
		return s.storeBatch(ctx, batch, outcome, position, summary)
	default:
		return ungerr.Unknownf("invalid embedding job state %q", outcome.Status)
	}
}

// Item receipts recover committed vectors even if the result file later disappears.
func (s *embeddingService) storeBatch(ctx context.Context, batch entity.EmbeddingBatch, outcome embedding.Outcome, position string, summary *dto.CollectBatchesSummary) error {
	cardIDs, err := s.repo.ListBatchCardIDs(ctx, batch.ID)
	if err != nil {
		return err
	}
	rows, unmatched := mapper.ToCardEmbeddings(outcome.Vectors, cardIDs, batch.Model, batch.Source)
	batch.Outcomes = make(map[string]string, len(cardIDs))
	for _, id := range cardIDs {
		state := "missing"
		if _, ok := outcome.Failures[id.String()]; ok {
			state = "failed"
		}
		batch.Outcomes[id.String()] = state
	}
	for i := range rows {
		rows[i].ImageVersion = batch.ImageVersions[rows[i].CardID.String()]
		batch.Outcomes[rows[i].CardID.String()] = "success"
	}
	if len(unmatched) > 0 {
		batch.CollectionError = "Provider returned keys outside the saved manifest; those results were ignored."
	}
	stored, err := s.repo.StoreBatchResults(ctx, &batch, rows)
	if err != nil {
		summary.FailedToSave += len(rows)
		return err
	}
	summary.NewlyEmbedded += stored
	logger.Infof("%s embedding results persisted", position)
	return s.finishBatch(ctx, batch, summary)
}

func (s *embeddingService) finishBatch(ctx context.Context, batch entity.EmbeddingBatch, summary *dto.CollectBatchesSummary) error {
	for _, state := range batch.Outcomes {
		switch state {
		case "success":
			summary.Embedded++
		case "failed", "missing":
			summary.Invalid++
			summary.Failed++
		case "obsolete":
			summary.Stale++
		}
	}
	if batch.CollectionError != "" {
		summary.Failed++
	}
	batch.State = entity.EmbeddingBatchCollected
	now := time.Now()
	batch.CollectedAt = &now
	batch.NextCheckAt = nil
	if err := s.repo.SaveCollection(ctx, batch); err != nil {
		return err
	}
	summary.Collected++
	return nil
}

func (s *embeddingService) finishCollect(summary dto.CollectBatchesSummary, started time.Time) dto.CollectBatchesSummary {
	summary.Elapsed = time.Since(started)
	logger.Infof(
		"collected in %s: %d of %d batch(es) collected, %d still running, %d failed at the provider, %d embedded, %d failed",
		summary.Elapsed, summary.Collected, summary.Batches, summary.Running, summary.FailedBatches, summary.Embedded, summary.Failed,
	)
	return summary
}
