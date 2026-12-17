package service

import (
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogImageReportKeepsFailedCountsUnknown(t *testing.T) {
	ctx, report := WithCatalogMediaReport(t.Context(), entity.CatalogHostImages)
	cards := mocks.NewMockCardRepository(t)
	cards.EXPECT().ImageReportCounts(ctx).Return(repository.CardImageReportCounts{}, assert.AnError).Once()
	svc := &CatalogImageService{cards: cards}
	svc.reportImages(ctx)
	reports := report.Reports()[entity.CatalogHostImages]
	require.Len(t, reports, 1)
	require.Len(t, reports[0].Counts, 8)
	for _, count := range reports[0].Counts {
		assert.Nil(t, count.Value, count.Name)
	}
}
