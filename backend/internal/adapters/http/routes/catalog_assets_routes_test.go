package routes

import (
	"errors"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogAssetsKeepHostedOriginalAcrossResizeFailure(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	series := entity.Series{GameID: c.set.GameID, Code: "evolusi-mega", Name: "Fixture series"}
	require.NoError(t, api.db.Create(&series).Error)
	require.NoError(t, api.db.Model(&c.set).Updates(map[string]any{"updated_by": entity.SourcePokemonAsia, "source_image_url": "https://asia.pokemon-card.com/fixture/cover"}).Error)
	images := mocks.NewMockAssetImageService(t)
	source := mocks.NewMockSetCoverHost(t)
	images.EXPECT().HostSeries(mock.Anything, mock.Anything).Return("series/fixture.webp", nil).Once()
	source.EXPECT().HostExpansionSetCover(mock.Anything, mock.Anything).Return("expansion-sets/original", nil).Once()
	images.EXPECT().PresizeCover(mock.Anything, mock.MatchedBy(func(req dto.SetCoverRequest) bool {
		return req.ID == c.set.ID && req.ImageKey == "expansion-sets/original"
	})).Return("", errors.New("resize failed")).Once()
	assets := service.NewCatalogAssetService(crud.NewTransactor(api.db), crud.NewRepository[entity.Series](api.db), crud.NewRepository[entity.ExpansionSet](api.db), images, source)
	require.Error(t, assets.Host(t.Context()))
	var set entity.ExpansionSet
	require.NoError(t, api.db.First(&set, "id = ?", c.set.ID).Error)
	assert.Equal(t, "expansion-sets/original", set.ImageKey, "resize failure must not lose a hosted original")
	assert.Empty(t, set.CoverKey)
	// A retry needs no second original download. Successful live rows remain in place.
	images.EXPECT().HostSeries(mock.Anything, mock.Anything).Return("series/fixture.webp", nil).Once()
	images.EXPECT().PresizeCover(mock.Anything, mock.Anything).Return("expansion-sets/cover.webp", nil).Once()
	require.NoError(t, assets.Host(t.Context()))
	require.NoError(t, api.db.First(&set, "id = ?", c.set.ID).Error)
	assert.Equal(t, "expansion-sets/cover.webp", set.CoverKey)
	assert.True(t, set.Published)
	assert.Equal(t, entity.SourcePokemonAsia, set.UpdatedBy)
}
