package service

import (
	"context"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

// RecordCatalogAsset separates checked asset snapshots from attempt changes.
func RecordCatalogAsset(ctx context.Context, assetType, outcome string) {
	report, ok := ctx.Value(catalogMediaReportKey{}).(*CatalogMediaReport)
	if !ok {
		return
	}
	report.mu.Lock()
	defer report.mu.Unlock()
	operation := report.operation(entity.CatalogHostAssets, assetType)
	if len(operation.Counts) == 0 {
		for _, name := range []string{"Already hosted", "Newly hosted", "Missing", "Failed"} {
			kind := "snapshot"
			if name == "Newly hosted" || name == "Failed" {
				kind = "attempt-change"
			}
			operation.Counts = append(operation.Counts, entity.CatalogReportCount{Name: name, Unit: "assets", Kind: kind, Value: new(int64(0))})
		}
	}
	for i := range operation.Counts {
		if operation.Counts[i].Name == outcome {
			*operation.Counts[i].Value++
		}
	}
}
