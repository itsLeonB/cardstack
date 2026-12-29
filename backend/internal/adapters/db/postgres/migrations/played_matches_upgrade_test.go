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

func TestPlayedMatchesUpgradePreservesExistingRecords(t *testing.T) {
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		envOr("DB_HOST", "localhost"), envOr("DB_PORT", "5432"), envOr("DB_USER", "cardstack"),
		envOr("DB_PASSWORD", "cardstack"), privateDB(t))
	db, err := gorm.Open(postgres.Open(dsn))
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	require.NoError(t, Up(t.Context(), sqlDB))
	raw, err := Migrations.ReadFile("20270107000000_played_match_retry_columns.sql")
	require.NoError(t, err)
	up, down, found := strings.Cut(string(raw), "-- +goose Down")
	require.True(t, found)
	for _, stage := range []string{"original", "versioned", "current"} {
		t.Run(stage, func(t *testing.T) {
			require.NoError(t, runMigrationInRollback(t, db.WithContext(t.Context()), func(tx *gorm.DB) {
				var id string
				require.NoError(t, tx.Raw(`WITH account AS (
					INSERT INTO users (auth_provider, auth_subject, email) VALUES ('clerk', 'match-upgrade', 'match@example.com') RETURNING id
				), owner AS (
					INSERT INTO user_profiles (user_id, name, slug) SELECT id, 'Match', 'match-upgrade' FROM account RETURNING id
				)
				INSERT INTO played_matches (profile_id, deck_id, deck_display_name, deck_key_pokemon, notes, result, version, creation_key)
				SELECT id, uuidv7(), 'Saved Deck', '["Dragapult ex"]', 'Keep this Match', 'win', 7, 'existing-key' FROM owner RETURNING id`).Scan(&id).Error)
				// Reproduce each deployed schema without changing its recorded migration.
				if stage != "current" {
					require.NoError(t, tx.Exec(`ALTER TABLE played_matches DROP COLUMN creation_key`).Error)
				}
				if stage == "original" {
					require.NoError(t, tx.Exec(`ALTER TABLE played_matches DROP COLUMN version`).Error)
				}
				require.NoError(t, tx.Exec(up).Error)
				require.NoError(t, tx.Exec(up).Error)
				require.NoError(t, tx.Exec(down).Error)
				var got struct {
					CreationKey string
					Version     int
					Notes       string
					Result      string
				}
				require.NoError(t, tx.Table("played_matches").Select("creation_key, version, notes, result").Where("id = ?", id).Scan(&got).Error)
				if stage == "current" {
					assert.Equal(t, "existing-key", got.CreationKey)
				} else {
					assert.Equal(t, "legacy:"+id, got.CreationKey)
				}
				if stage == "original" {
					assert.Equal(t, 1, got.Version)
				} else {
					assert.Equal(t, 7, got.Version)
				}
				assert.Equal(t, "Keep this Match", got.Notes)
				assert.Equal(t, "win", got.Result)
			}))
		})
	}
}
