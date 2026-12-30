package repository

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/datatypes"
)

func TestCardSourceRepository_ListForComparison(t *testing.T) {
	db := testDB(t)
	fixture := newCatalogFixture(t, db)
	set := fixture.newExpansionSet(t, db, nil, nil)
	otherSet := fixture.newExpansionSet(t, db, nil, nil)
	card := fixture.newCard(t, db, set.ID, func(card *entity.Card) {
		card.ImageVersion = "selected-version"
		card.Raw = strings.Repeat("large upstream payload", 16000)
	})
	repo := NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db))
	for i, scope := range []struct {
		setID    uuid.UUID
		accepted *uuid.UUID
		reason   string
	}{
		{set.ID, &set.ID, ""},
		{otherSet.ID, &set.ID, "source-identity-changed"},
		{set.ID, nil, "comparison-image-unavailable"},
		{otherSet.ID, &otherSet.ID, ""},
	} {
		var cardID *uuid.UUID
		acceptedNumber := ""
		if scope.accepted != nil {
			cardID, acceptedNumber = &card.ID, "001"
		}
		_, err := repo.Insert(t.Context(), entity.CardSourceRecord{
			Source: entity.SourcePokemonAsia, UpstreamID: set.ID.String() + string(rune('a'+i)), ExpansionSetID: scope.setID,
			CardID: cardID, AcceptedExpansionSetID: scope.accepted, AcceptedNumber: acceptedNumber,
			Number: "002", Name: "source name", ReferenceURL: "https://example.com/card", Reason: scope.reason,
			ObservedCard: card, Candidates: datatypes.JSONSlice[entity.CardDuplicateCandidate]{{CardID: &card.ID, Reason: "similar-image"}},
			Decision: "same", DecisionCardID: &card.ID, ReviewedVersion: "reviewed", ResolvedVersion: "resolved",
			DecisionHistory: datatypes.JSONSlice[entity.CardSourceDecision]{{Decision: "same", Observation: card}},
			ReusedNumber:    true, ComparisonFailed: true, ImageURL: "https://example.com/image",
			ImageState: "hosted", ValidatedImageVersion: card.ImageVersion, HostedImageVersion: card.ImageVersion,
			HostedImageKey: "hosted/key", LocalImageVersion: "local-version", LocalImageEvidence: datatypes.JSONSlice[float32]{0.25, 0.75},
		})
		require.NoError(t, err)
	}

	full, err := repo.ListForSet(t.Context(), set.ID)
	require.NoError(t, err)
	require.Len(t, full, 3)
	narrow, err := repo.ListForComparison(t.Context(), set.ID)
	require.NoError(t, err)
	require.Len(t, narrow, len(full))
	for i, original := range full {
		assert.Equal(t, card.Raw, original.ObservedCard.Raw)
		require.Len(t, original.DecisionHistory, 1)
		require.Len(t, original.Candidates, 1)
		assert.Equal(t, original.HoldReason(), narrow[i].HoldReason())
		original.ObservedCard, original.DecisionHistory, original.Candidates = entity.Card{}, nil, nil
		if original.Card != nil {
			original.Card = &entity.Card{BaseEntity: crud.BaseEntity{ID: card.ID}, ImageVersion: card.ImageVersion}
		}
		assert.Equal(t, original, narrow[i], "only review payloads and unused Card fields may change")
	}

	_, err = repo.ListForComparison(t.Context(), uuid.Nil)
	require.Error(t, err)
	empty, err := repo.ListForComparison(t.Context(), uuid.New())
	require.NoError(t, err)
	assert.Empty(t, empty)
}
