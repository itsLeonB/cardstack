package service

import (
	"context"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func recordImageTransfer(ctx context.Context, name string) {
	RecordCatalogMediaCount(ctx, entity.CatalogHostImages, "Card image transfers", entity.CatalogReportCount{Name: name, Unit: "images", Kind: "attempt-change", Value: new(int64(1))})
}

func (s *CatalogImageService) reportImages(ctx context.Context) {
	if _, ok := ctx.Value(catalogMediaReportKey{}).(*CatalogMediaReport); !ok {
		return
	}
	counts, err := s.cards.ImageReportCounts(ctx)
	if err != nil {
		logger.Errorf("Catalog image coverage report unavailable: %v", err)
	}
	for _, item := range []struct {
		name, unit string
		value      int64
	}{
		{"Cards with a hosted image", "Cards", counts.Covered},
		{"Cards without a hosted image", "Cards", counts.Uncovered},
		{"Valid Source images", "Source images", counts.Valid},
		{"Missing Source images", "Source images", counts.Missing},
		{"Invalid Source images", "Source images", counts.Invalid},
		{"Source image availability unknown", "Source images", counts.Unknown},
		{"Already hosted images", "Source images", counts.Hosted},
		{"Cards using fallback", "Cards", counts.Fallback},
	} {
		var value *int64
		if err == nil {
			value = new(item.value)
		}
		RecordCatalogMediaCount(ctx, entity.CatalogHostImages, "Card image coverage", entity.CatalogReportCount{Name: item.name, Unit: item.unit, Kind: "snapshot", Value: value})
	}
}
