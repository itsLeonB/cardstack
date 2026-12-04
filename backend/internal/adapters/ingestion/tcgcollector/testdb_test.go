package tcgcollector

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/db/postgres/migrations"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/kelseyhightower/envconfig"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// TestMain initializes the package-global logger before any test runs: it's
// normally set up once in cmd/*/main.go, but client.go's retry path now logs
// through it too, and logger.Global is nil (a call panics) until Init runs.
func TestMain(m *testing.M) {
	logger.Init("pokemonasia_test")
	os.Exit(m.Run())
}

// testDBConfig holds this file's Postgres DSN pieces, loaded via envconfig
// with the same bare DB_* env var names internal/domain/repository's
// testDB helper reads manually.
type testDBConfig struct {
	Host     string `envconfig:"DB_HOST" default:"localhost"`
	Port     string `envconfig:"DB_PORT" default:"5432"`
	User     string `envconfig:"DB_USER" default:"cardstack"`
	Password string `envconfig:"DB_PASSWORD" default:"cardstack"`
	Name     string `envconfig:"DB_NAME" default:"cardstack"`
}

// Each test gets its own database because upstream source IDs are global.
func testDB(t *testing.T) *gorm.DB {
	t.Helper()

	var cfg testDBConfig
	if err := envconfig.Process("", &cfg); err != nil {
		t.Fatalf("loading test DB config: %v", err)
	}

	base, err := gorm.Open(postgres.Open(fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable", cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Name)), &gorm.Config{})
	require.NoError(t, err)
	sqlBase, err := base.DB()
	require.NoError(t, err)
	name := "ingestion_test_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	require.NoError(t, base.Exec(`CREATE DATABASE "`+name+`"`).Error)
	t.Cleanup(func() {
		assert.NoError(t, base.Exec(`DROP DATABASE "`+name+`" WITH (FORCE)`).Error)
		assert.NoError(t, sqlBase.Close())
	})
	t.Setenv("DB_NAME", name)
	cfg.Name = name
	dsn := fmt.Sprintf(
		"host=%s port=%s user=%s password=%s dbname=%s sslmode=disable",
		cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Name,
	)

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("connecting to test postgres (see internal/domain/repository's testDB doc comment for how to start one locally): %v", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("getting sql.DB: %v", err)
	}
	// Unclosed per-test pools exhaust Postgres's connection limit.
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := migrations.Up(t.Context(), sqlDB); err != nil {
		t.Fatalf("running migrations: %v", err)
	}

	return db
}

// uniqueCode returns a set/series/rarity code unique to this test run, so
// tests never collide with each other or leftover rows regardless of run
// order (mirrors internal/domain/repository's uniqueEmail).
func uniqueCode(t *testing.T) string {
	t.Helper()
	return uuid.NewString()
}
