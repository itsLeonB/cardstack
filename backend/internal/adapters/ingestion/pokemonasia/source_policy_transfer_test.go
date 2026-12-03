package pokemonasia

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/kelseyhightower/envconfig"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type transferConn struct {
	net.Conn
	bytes *atomic.Int64
}

func (c *transferConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.bytes.Add(int64(n))
	return n, err
}

func transferDB(t *testing.T) (*gorm.DB, *atomic.Int64) {
	t.Helper()
	// Run migrations through the normal fixture before opening the measured pool.
	testDB(t)
	var cfg testDBConfig
	require.NoError(t, envconfig.Process("", &cfg))
	config, err := pgx.ParseConfig(fmt.Sprintf("host=%s port=%s user=%s password=%s dbname=%s sslmode=disable", cfg.Host, cfg.Port, cfg.User, cfg.Password, cfg.Name))
	require.NoError(t, err)
	var received atomic.Int64
	config.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return &transferConn{Conn: conn, bytes: &received}, nil
	}
	pool := stdlib.OpenDB(*config)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { assert.NoError(t, pool.Close()) })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	require.NoError(t, err)
	return db.WithContext(t.Context()), &received
}

func TestAsiaSaveCardTransferDoesNotIncludeUnrelatedSourcePages(t *testing.T) {
	db, received := transferDB(t)
	in := NewIngester(db, nil)
	ctx := t.Context()
	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	in.gameID = game.ID
	locale, err := in.upsertLocale(ctx, "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(ctx, game.ID, "Transfer "+uniqueCode(t))
	require.NoError(t, err)
	set, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, series.ID, expansionListing{Code: uniqueCode(t), Name: "Transfer", ReleaseDate: mustParseDate(t, "01-01-2026")})
	require.NoError(t, err)
	rarity, err := in.resolveRarityID(ctx, "C")
	require.NoError(t, err)
	cards := make([]entity.Card, 100)
	for i := range cards {
		cards[i] = mapCard(cardDetail{LocalID: fmt.Sprintf("%03d", i+1), Name: "Card", Category: categoryTrainer}, set.ID, rarity, "source", nil)
		cards[i].Raw = strings.Repeat("x", 20_480)
	}
	require.NoError(t, db.WithContext(ctx).Create(&cards).Error)
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(t, db.WithContext(cleanupCtx).Where("expansion_set_id = ?", set.ID).Delete(&entity.Card{}).Error)
	})
	before := received.Load()
	saved, state, err := in.saveCard(ctx, cards[0])
	bytes := received.Load() - before
	require.NoError(t, err)
	assert.Equal(t, cards[0].ID, saved.ID)
	assert.Equal(t, cards[0].Raw, saved.Raw, "the matching Card keeps its source page")
	assert.Equal(t, "skipped", state)
	t.Logf("100 Cards, 20480 raw bytes each: save received %d database bytes", bytes)
	assert.Less(t, bytes, int64(40_000), "one save must not transfer unrelated Cards' source pages")
}
