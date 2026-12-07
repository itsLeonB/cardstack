package pokemonasia

import (
	"testing"

	"github.com/google/uuid"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAsiaPromotesCollectorCardWithoutReplacingIdentityOrHostedAssets(t *testing.T) {
	in := testIngester(t)
	game, err := in.upsertGame(t.Context())
	require.NoError(t, err)
	in.gameID = game.ID
	locale, err := in.upsertLocale(t.Context(), "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(t.Context(), game.ID, "Test "+uniqueCode(t))
	require.NoError(t, err)
	set, err := in.upsertExpansionSet(t.Context(), game.ID, locale.ID, series.ID, expansionListing{Code: uniqueCode(t), Name: "Set", ReleaseDate: mustParseDate(t, "01-01-2026")})
	require.NoError(t, err)
	rarity, err := in.resolveRarityID(t.Context(), "C")
	require.NoError(t, err)
	original, err := in.cards.Insert(t.Context(), entity.Card{ExpansionSetID: set.ID, RarityID: rarity, LocalID: "1", Name: "Collector name", Category: categoryTrainer, CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector, ImageKey: "cards/kept", ImageVersion: "kept-version"})
	require.NoError(t, err)
	official := mapCard(cardDetail{LocalID: "001", Name: "Asia name", Category: categoryTrainer}, set.ID, rarity, "asia-source", nil)
	saved, _, err := in.saveCard(t.Context(), official, dto.CardSourceObservation{UpstreamID: "1001", Number: "001"})
	require.NoError(t, err)
	assert.Equal(t, original.ID, saved.ID)
	assert.Equal(t, "1", saved.LocalID)
	assert.Equal(t, "Asia name", saved.Name)
	assert.Equal(t, entity.SourceTCGCollector, saved.CreatedBy)
	assert.Equal(t, entity.SourcePokemonAsia, saved.UpdatedBy)
	assert.Equal(t, "cards/kept", saved.ImageKey)
	assert.Equal(t, "kept-version", saved.ImageVersion)
	// Two existing numeric aliases must not let a source choose one identity at random.
	alias := original
	alias.LocalID = "001"
	alias.ID = uuid.Nil
	_, err = in.cards.Insert(t.Context(), alias)
	require.NoError(t, err)
	saved, _, err = in.saveCard(t.Context(), official, dto.CardSourceObservation{UpstreamID: "1001", Number: "001"})
	require.NoError(t, err)
	assert.Equal(t, original.ID, saved.ID, "known source identity wins over later number ambiguity")
	_, state, err := in.saveCard(t.Context(), official, dto.CardSourceObservation{UpstreamID: "1002", Number: "001"})
	require.NoError(t, err)
	assert.Equal(t, "held", state)
}
