package mapper

import (
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToCatalogSubmissionReport(summary dto.SubmitCatalogSummary, observedAt time.Time) entity.CatalogOperationReport {
	var total, noImage, embedded, inFlight *int64
	if summary.CountsAvailable {
		total, noImage, embedded, inFlight = &summary.Total, &summary.NoImage, &summary.AlreadyEmbedded, &summary.InFlight
	}
	return entity.CatalogOperationReport{Name: "submit-embedding-inputs", Origin: entity.CatalogSubmitEmbeddings, RecordedAt: observedAt, Counts: []entity.CatalogReportCount{
		{Name: "Cards checked", Unit: "Cards", Kind: "snapshot", Value: total},
		{Name: "Cards without images", Unit: "Cards", Kind: "snapshot", Value: noImage},
		{Name: "Cards already embedded", Unit: "Cards", Kind: "snapshot", Value: embedded},
		{Name: "Cards in saved submissions (acceptance may be unknown)", Unit: "Cards", Kind: "snapshot", Value: inFlight},
		{Name: "Confirmed submitted inputs", Unit: "images", Kind: "attempt-change", Value: new(int64(summary.Submitted))},
		{Name: "Confirmed new provider jobs", Unit: "jobs", Kind: "attempt-change", Value: new(int64(summary.Batches))},
		{Name: "Failed image preparations", Unit: "images", Kind: "attempt-change", Value: new(int64(summary.Failed))},
	}}
}

func ToCatalogCollectionReport(summary dto.CollectBatchesSummary, observedAt time.Time) entity.CatalogOperationReport {
	var batches, running *int64
	if summary.CountsAvailable {
		batches, running = new(int64(summary.Batches)), new(int64(summary.Running))
	}
	return entity.CatalogOperationReport{Name: "collect-embedding-results", Origin: entity.CatalogCollectEmbeddings, RecordedAt: observedAt, Counts: []entity.CatalogReportCount{
		{Name: "Jobs listed", Unit: "jobs", Kind: "snapshot", Value: batches},
		{Name: "Jobs observed processing", Unit: "jobs", Kind: "snapshot", Value: running},
		{Name: "Collected jobs", Unit: "jobs", Kind: "attempt-change", Value: new(int64(summary.Collected))},
		{Name: "Failed jobs", Unit: "jobs", Kind: "attempt-change", Value: new(int64(summary.FailedBatches))},
		{Name: "Saved embeddings", Unit: "results", Kind: "attempt-change", Value: new(int64(summary.NewlyEmbedded))},
		{Name: "Collection errors", Unit: "errors", Kind: "attempt-change", Value: new(int64(summary.Failed))},
	}}
}
