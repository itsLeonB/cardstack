package catalogrunner

import (
	"context"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/ungerr"
)

func collectEmbeddingReports(ctx context.Context, embeddings service.EmbeddingService, observe func([]entity.CatalogOperationReport, bool, bool)) ([]entity.CatalogOperationReport, error) {
	var evidence []entity.CatalogOperationReport
	failed, succeeded := false, false
	for {
		summary, err := embeddings.CollectBatches(ctx)
		evidence = append(evidence, mapper.ToCatalogCollectionReport(summary, time.Now().UTC()))
		failed = failed || summary.Failed > 0 || summary.FailedBatches > 0 || summary.FailedToSave > 0 || err != nil
		succeeded = succeeded || summary.Embedded > 0 || summary.Collected > 0
		observe(evidence, summary.Running > 0, failed)
		if err != nil {
			return evidence, err
		}
		if summary.Running == 0 {
			if failed {
				err := ungerr.Unknown("Embedding collection has failures; known jobs and successful vectors were kept")
				if succeeded {
					return evidence, &apperr.CatalogPartialError{Err: err}
				}
				return evidence, err
			}
			return evidence, nil
		}
		wait := summary.CheckAfter
		if wait <= 0 {
			wait = time.Minute
		}
		logger.Infof("embedding jobs are running; checking in %s", wait)
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return evidence, ctx.Err()
		case <-timer.C:
		}
	}
}
