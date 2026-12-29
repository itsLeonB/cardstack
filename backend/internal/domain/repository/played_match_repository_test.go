package repository

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestPlayedMatchPageKeepsCountAndRowsInOneSnapshot(t *testing.T) {
	db := testDB(t)
	owner := newTestProfile(t, db, "Match snapshot")
	repo := NewPlayedMatchRepository(crud.NewRepository[entity.PlayedMatch](db))
	newMatch := func() entity.PlayedMatch {
		return entity.PlayedMatch{
			ProfileID: owner.ID, CreationKey: uuid.NewString(), Version: 1,
			PlayedDate: time.Now().UTC(), FirstPlayer: "unknown", DeckID: uuid.New(),
			DeckDisplayName: "Budew", DeckKeyPokemon: []string{"Budew"}, OpponentKeyPokemon: []string{},
		}
	}
	before, err := repo.Insert(t.Context(), newMatch())
	require.NoError(t, err)
	inserted := false
	const callback = "insert-match-after-count"
	require.NoError(t, db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table != "played_matches" || inserted {
			return
		}
		if _, count := tx.Statement.Dest.(*int64); !count {
			return
		}
		inserted = true
		// A separate connection commits between the count and page reads.
		_, insertErr := repo.Insert(t.Context(), newMatch())
		require.NoError(t, insertErr)
	}))
	t.Cleanup(func() { require.NoError(t, db.Callback().Query().Remove(callback)) })
	matches, total, err := repo.FindPage(t.Context(), owner.ID, 1, 10)
	require.NoError(t, err)
	require.True(t, inserted)
	assert.Equal(t, 1, total)
	require.Len(t, matches, 1)
	assert.Equal(t, before.ID, matches[0].ID)
	matches, total, err = repo.FindPage(t.Context(), owner.ID, 1, 10)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Len(t, matches, 2)
}
