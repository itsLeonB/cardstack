package service

import (
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogAssetErrorsIdentifyOperationAndAsset(t *testing.T) {
	for _, tc := range []struct {
		name, operation string
		series          bool
	}{
		{"Series lookup", "looking up Series", true},
		{"Series hosting", "hosting Series logo", true},
		{"Series update", "updating Series logo", true},
		{"cover lookup", "looking up Expansion Set", false},
		{"cover hosting", "hosting Expansion Set cover", false},
		{"original update", "updating Expansion Set original image", false},
		{"cover presizing", "presizing Expansion Set cover", false},
		{"cover update", "updating Expansion Set cover", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			id := uuid.New()
			series := mocks.NewMockRepository[entity.Series](t)
			sets := mocks.NewMockRepository[entity.ExpansionSet](t)
			images := mocks.NewMockAssetImageService(t)
			source := mocks.NewMockSetCoverHost(t)
			svc := NewCatalogAssetService(nil, series, sets, images, source)
			failure := error(assert.AnError)
			if tc.name == "cover presizing" {
				failure = &apperr.CatalogPartialError{Err: assert.AnError}
			}
			var err error
			if tc.series {
				row := entity.Series{BaseEntity: crud.BaseEntity{ID: id}, Code: "scarlet-violet"}
				if tc.name == "Series lookup" {
					series.EXPECT().FindFirst(ctx, mock.Anything).Return(entity.Series{}, failure).Once()
				} else {
					series.EXPECT().FindFirst(ctx, mock.Anything).Return(row, nil).Once()
					if tc.name == "Series hosting" {
						images.EXPECT().HostSeries(ctx, mock.Anything).Return("", failure).Once()
					} else {
						images.EXPECT().HostSeries(ctx, mock.Anything).Return("series/new.webp", nil).Once()
						series.EXPECT().Update(ctx, mock.Anything).Return(entity.Series{}, failure).Once()
					}
				}
				_, err = svc.hostSeries(ctx, id)
			} else {
				row := entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: id}, UpdatedBy: entity.SourcePokemonAsia, SourceImageURL: "https://asia.pokemon-card.com/cover.png"}
				if tc.name == "cover lookup" {
					sets.EXPECT().FindFirst(ctx, mock.Anything).Return(entity.ExpansionSet{}, failure).Once()
				} else {
					sets.EXPECT().FindFirst(ctx, mock.Anything).Return(row, nil).Once()
					if tc.name == "cover hosting" {
						source.EXPECT().HostExpansionSetCover(ctx, row).Return("", failure).Once()
					} else {
						source.EXPECT().HostExpansionSetCover(ctx, row).Return("original", nil).Once()
						if tc.name == "original update" {
							sets.EXPECT().Update(ctx, mock.Anything).Return(entity.ExpansionSet{}, failure).Once()
						} else {
							row.ImageKey = "original"
							sets.EXPECT().Update(ctx, row).Return(row, nil).Once()
							if tc.name == "cover presizing" {
								images.EXPECT().PresizeCover(ctx, mock.Anything).Return("", failure).Once()
							} else {
								images.EXPECT().PresizeCover(ctx, mock.Anything).Return("cover.webp", nil).Once()
								row.CoverKey = "cover.webp"
								sets.EXPECT().Update(ctx, row).Return(entity.ExpansionSet{}, failure).Once()
							}
						}
					}
				}
				_, err = svc.hostCover(ctx, id)
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.operation+" "+id.String())
			assert.ErrorIs(t, err, assert.AnError)
			assert.Equal(t, tc.name == "cover presizing", apperr.IsCatalogPartial(err))
		})
	}
}
