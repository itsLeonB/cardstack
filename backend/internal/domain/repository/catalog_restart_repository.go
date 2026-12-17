package repository

import (
	"context"
	"slices"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

// RestartWork reads execution inputs, never attempt report totals.
func (r *catalogRunRepository) RestartWork(ctx context.Context, model string) (dto.CatalogRestartWork, error) {
	out := dto.CatalogRestartWork{SourceRecords: map[string]int64{}, KnownJobs: []string{}, UnknownSubmissions: []uuid.UUID{}}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return out, err
	}
	records, err := crud.NewRepository[entity.CardSourceRecord](db).FindAll(ctx, crud.Specification[entity.CardSourceRecord]{PreloadRelations: []string{"Card"}})
	if err != nil {
		return out, err
	}
	for _, record := range records {
		out.SourceRecords[record.RoutineWork()]++
	}
	embeddings := NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](db))
	pending, err := embeddings.ListPendingCards(ctx, model, "catalog", "")
	if err != nil {
		return out, err
	}
	out.EligibleEmbeddings = int64(len(pending))
	cards, err := NewCardRepository(crud.NewRepository[entity.Card](db)).ListImageIDs(ctx)
	if err != nil {
		return out, err
	}
	out.ImageCards = int64(len(cards))
	var batches []entity.EmbeddingBatch
	if err := db.Where("state IN ?", []string{"submitted", "uncertain"}).Order("id").Find(&batches).Error; err != nil {
		return out, ungerr.Wrap(err, "reading Restart provider jobs")
	}
	for _, batch := range batches {
		if batch.JobName != "" {
			out.KnownJobs = append(out.KnownJobs, batch.JobName)
		} else if batch.State == "uncertain" {
			out.UnknownSubmissions = append(out.UnknownSubmissions, batch.ID)
		}
	}
	slices.Sort(out.KnownJobs)
	return out, nil
}

type catalogSubmissionConsentKey struct{}

// WithCatalogSubmissionConsent limits a worker to the exact unknown submissions the Admin approved.
func WithCatalogSubmissionConsent(ctx context.Context, ids []uuid.UUID) context.Context {
	return context.WithValue(ctx, catalogSubmissionConsentKey{}, ids)
}
