package service

import (
	"context"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

// RecordCatalogAsset separates checked asset snapshots from attempt changes.
func RecordCatalogAsset(ctx context.Context, assetType, outcome string) {
	report, ok := ctx.Value(catalogMediaReportKey{}).(*CatalogMediaReport)
	if !ok {
		return
	}
	// Read and replace the running total under the same lock used by image evidence.
	report.mu.Lock()
	defer report.mu.Unlock()
	operations := report.reports[entity.CatalogHostAssets]
	index := -1
	for i, item := range operations {
		if item.Name == assetType {
			index = i
			break
		}
	}
	if index < 0 {
		counts := []entity.CatalogReportCount{}
		for _, name := range []string{"Already hosted", "Newly hosted", "Missing", "Failed"} {
			kind := "snapshot"
			if name == "Newly hosted" || name == "Failed" {
				kind = "attempt-change"
			}
			counts = append(counts, entity.CatalogReportCount{Name: name, Unit: "assets", Kind: kind, Value: new(int64(0))})
		}
		operations = append(operations, entity.CatalogOperationReport{Name: assetType, Origin: report.origin, Counts: counts})
		index = len(operations) - 1
	}
	for i := range operations[index].Counts {
		if operations[index].Counts[i].Name == outcome {
			*operations[index].Counts[i].Value++
		}
	}
	operations[index].RecordedAt = time.Now().UTC()
	report.reports[entity.CatalogHostAssets] = operations
}
