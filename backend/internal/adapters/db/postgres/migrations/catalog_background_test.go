package migrations

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

func TestCatalogBackgroundMigration_RoundTripWithoutWorkflowHistory(t *testing.T) {
	dsn := fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		envOr("DB_HOST", "localhost"), envOr("DB_PORT", "5432"), envOr("DB_USER", "cardstack"),
		envOr("DB_PASSWORD", "cardstack"), privateDB(t))
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, sqlDB.Close()) })
	require.NoError(t, Up(t.Context(), sqlDB))

	raw, err := Migrations.ReadFile("20261207000000_catalog_background.sql")
	require.NoError(t, err)
	_, afterUp, found := strings.Cut(string(raw), "-- +goose Up")
	require.True(t, found)
	up, down, found := strings.Cut(afterUp, "-- +goose Down")
	require.True(t, found)

	require.NoError(t, runMigrationInRollback(t, db, func(tx *gorm.DB) {
		var historyTables int
		require.NoError(t, tx.Raw(`SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name LIKE 'catalog_%_items'`).Scan(&historyTables).Error)
		assert.Zero(t, historyTables, "the runner does not create per-item workflow tables")

		reportSQL, err := Migrations.ReadFile("20261226000000_catalog_attempt_reports.sql")
		require.NoError(t, err)
		_, reportDown, found := strings.Cut(string(reportSQL), "-- +goose Down")
		require.True(t, found)
		require.NoError(t, tx.Exec(reportDown).Error)
		require.NoError(t, tx.Exec(down).Error)
		var removed bool
		require.NoError(t, tx.Raw(`SELECT to_regclass('public.catalog_runs') IS NULL`).Scan(&removed).Error)
		assert.True(t, removed)

		require.NoError(t, tx.Exec(up).Error)
		var step string
		require.NoError(t, tx.Raw(`INSERT INTO catalog_runs (state) VALUES ('pending') RETURNING step`).Scan(&step).Error)
		assert.Equal(t, "ingest-asia", step)
		require.NoError(t, tx.Exec(`UPDATE catalog_runs SET state = 'failed', safe_error = 'fixture failure' WHERE state = 'pending'`).Error)
	}))
}
