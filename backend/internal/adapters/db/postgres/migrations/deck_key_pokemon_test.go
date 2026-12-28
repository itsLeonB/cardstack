package migrations

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestDeckKeyPokemonMigrationRoundTrip(t *testing.T) {
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		envOr("DB_HOST", "localhost"), envOr("DB_PORT", "5432"), envOr("DB_USER", "cardstack"),
		envOr("DB_PASSWORD", "cardstack"), privateDB(t))
	db, err := gorm.Open(postgres.Open(dsn))
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	require.NoError(t, Up(t.Context(), sqlDB))
	raw, err := Migrations.ReadFile("20270105000000_deck_key_pokemon.sql")
	require.NoError(t, err)
	up, down, found := strings.Cut(string(raw), "-- +goose Down")
	require.True(t, found)
	require.NoError(t, runMigrationInRollback(t, db.WithContext(t.Context()), func(tx *gorm.DB) {
		require.NoError(t, tx.Exec(down).Error)
		const names = `["Lillie's Clefairy", "Dragapult ex", "Dragapult"]`
		var id string
		require.NoError(t, tx.Raw(`WITH account AS (
			INSERT INTO users (auth_provider, auth_subject, email) VALUES ('clerk', 'deck-test', 'deck@example.com') RETURNING id
		), owner AS (
			INSERT INTO user_profiles (user_id, name, slug) SELECT id, 'Deck', 'deck-test' FROM account RETURNING id
		)
		INSERT INTO decks (profile_id, key_pokemon_names) SELECT id, ?::jsonb FROM owner RETURNING id`, names).Scan(&id).Error)
		require.NoError(t, tx.Exec(up).Error)
		var got []string
		require.NoError(t, tx.Table("deck_key_pokemon").Where("deck_id = ?", id).Order("position").Pluck("name", &got).Error)
		assert.Equal(t, []string{"Lillie's Clefairy", "Dragapult ex", "Dragapult"}, got)
		require.NoError(t, tx.Exec(down).Error)
		var restored string
		require.NoError(t, tx.Raw("SELECT key_pokemon_names::text FROM decks WHERE id = ?", id).Scan(&restored).Error)
		assert.JSONEq(t, names, restored)
	}))
}
