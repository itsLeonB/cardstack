package tcgcollector

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"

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
	return db, &received
}

func TestCollectorCardTargetTransferDoesNotIncludeUnrelatedSourcePages(t *testing.T) {
	db, received := transferDB(t)
	ctx := t.Context()
	game := seedCardGame(t, db)
	locale := seedLocale(t, db)
	set := seedTCGCollectorSet(t, db, game.ID, locale.ID, uniqueCode(t))
	var rarity entity.Rarity
	require.NoError(t, db.Where("game_id = ?", game.ID).First(&rarity).Error)
	cards := make([]entity.Card, 100)
	for i := range cards {
		cards[i] = entity.Card{ExpansionSetID: set.ID, RarityID: rarity.ID, LocalID: fmt.Sprintf("%03d", i+1), Name: "Card", Category: categoryTrainer, Raw: strings.Repeat("x", 20_480), CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector, ImageKey: "cards/kept", ImageVersion: "kept-version"}
	}
	require.NoError(t, db.Create(&cards).Error)
	t.Cleanup(func() { assert.NoError(t, db.Where("expansion_set_id = ?", set.ID).Delete(&entity.Card{}).Error) })
	in := NewIngester(db, nil)
	before := received.Load()
	var saved entity.Card
	err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		var err error
		saved, _, err = in.saveCard(ctx, cards[0], cardListing{Number: "001/100", Name: "Card", ImageURL: "https://static.tcgcollector.com/changed.webp"})
		return err
	})
	bytes := received.Load() - before
	require.NoError(t, err)
	assert.Equal(t, cards[0].ID, saved.ID)
	assert.Equal(t, cards[0].Raw, saved.Raw)
	assert.Equal(t, cards[0].ImageKey, saved.ImageKey)
	assert.Equal(t, cards[0].ImageVersion, saved.ImageVersion)
	assert.Equal(t, "https://static.tcgcollector.com/changed.webp", saved.SourceImageURL)
	t.Logf("100 Cards, 20480 raw bytes each: save received %d database bytes", bytes)
	assert.Less(t, bytes, int64(40_000), "one save must not transfer unrelated Cards' source pages")
}
