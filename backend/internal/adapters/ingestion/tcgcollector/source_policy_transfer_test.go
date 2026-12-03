package tcgcollector

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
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
	return db.WithContext(t.Context()), &received
}

func newTransferFixture(t *testing.T) (*gorm.DB, *atomic.Int64, entity.ExpansionSet, []entity.Card) {
	t.Helper()
	db, received := transferDB(t)
	ctx := t.Context()
	game := seedCardGame(t, db)
	locale := seedLocale(t, db)
	set := seedTCGCollectorSet(t, db, game.ID, locale.ID, uniqueCode(t))
	var rarity entity.Rarity
	require.NoError(t, db.WithContext(ctx).Where("game_id = ?", game.ID).First(&rarity).Error)
	cards := make([]entity.Card, 100)
	for i := range cards {
		cards[i] = entity.Card{ExpansionSetID: set.ID, RarityID: rarity.ID, LocalID: fmt.Sprintf("%03d", i+1), Name: "Card", Category: categoryTrainer, Raw: strings.Repeat("x", 20_480), CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector, ImageKey: "cards/kept", ImageVersion: "kept-version"}
	}
	require.NoError(t, db.WithContext(ctx).Create(&cards).Error)
	t.Cleanup(func() {
		cleanupCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		assert.NoError(t, db.WithContext(cleanupCtx).Where("expansion_set_id = ?", set.ID).Delete(&entity.Card{}).Error)
	})
	return db, received, set, cards
}

func TestCollectorCardTargetTransferDoesNotIncludeUnrelatedSourcePages(t *testing.T) {
	for _, tc := range []struct{ name, imageURL string }{
		{name: "unchanged"},
		{name: "changed", imageURL: "https://static.tcgcollector.com/changed.webp"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, received, _, cards := newTransferFixture(t)
			ctx := t.Context()
			in := NewIngester(db, nil)
			before := received.Load()
			var saved entity.Card
			err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
				var err error
				saved, _, err = in.saveCard(ctx, cards[0], cardListing{Number: "001/100", Name: "Card", ImageURL: tc.imageURL})
				return err
			})
			bytes := received.Load() - before
			require.NoError(t, err)
			assert.Equal(t, cards[0].ID, saved.ID)
			assert.Equal(t, cards[0].Raw, saved.Raw)
			assert.Equal(t, cards[0].ImageKey, saved.ImageKey)
			assert.Equal(t, cards[0].ImageVersion, saved.ImageVersion)
			assert.Equal(t, tc.imageURL, saved.SourceImageURL)
			t.Logf("100 Cards, 20480 raw bytes each: save received %d database bytes", bytes)
			assert.Less(t, bytes, int64(40_000), "one save must not transfer unrelated Cards' source pages")

		})
	}
}

func TestCollectorImageObservationsReadUnchangedCardsInOneBatch(t *testing.T) {
	for _, changed := range []int{0, 1} {
		name := "unchanged"
		if changed == 1 {
			name = "one changed"
		}
		t.Run(name, func(t *testing.T) {
			db, received, set, cards := newTransferFixture(t)
			ctx := t.Context()
			const sourceURL = "https://static.tcgcollector.com/kept.webp"
			const changedURL = "https://static.tcgcollector.com/changed.webp"
			require.NoError(t, db.WithContext(ctx).Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Update("source_image_url", sourceURL).Error)
			listings := make([]cardListing, len(cards))
			for i, card := range cards {
				listings[i] = cardListing{Number: card.LocalID + "/100", Name: card.Name, ImageURL: sourceURL}
			}
			if changed == 1 {
				listings[0].ImageURL = changedURL
			}
			queries := 0
			require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:observation_reads", func(tx *gorm.DB) {
				if !tx.DryRun {
					queries++
				}
			}))
			in := NewIngester(db, nil)
			var bytes int64
			var reads int
			err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
				locked, err := in.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: set.ID}}, ForUpdate: true})
				if err != nil {
					return err
				}
				before := received.Load()
				queries = 0
				err = in.observeCardImages(ctx, locked, listings)
				bytes, reads = received.Load()-before, queries
				return err
			})
			require.NoError(t, err)
			t.Logf("100 held Cards, %d changed images: %d database bytes, %d SELECTs", changed, bytes, reads)
			assert.Positive(t, bytes)
			assert.LessOrEqual(t, reads, 1+changed, "one batch plus only changed Cards may need full reads")
			assert.Less(t, bytes, int64(20_000+changed*30_000), "unchanged Cards' source pages must not cross this boundary")
			var stored []entity.Card
			require.NoError(t, db.WithContext(ctx).Where("expansion_set_id = ?", set.ID).Order("local_id").Find(&stored).Error)
			require.Len(t, stored, len(cards))
			for i, card := range stored {
				expectedURL := sourceURL
				if i == 0 && changed == 1 {
					expectedURL = changedURL
				}
				assert.Equal(t, cards[i].ID, card.ID)
				assert.Equal(t, expectedURL, card.SourceImageURL)
				assert.Equal(t, cards[i].Raw, card.Raw)
				assert.Equal(t, cards[i].ImageKey, card.ImageKey)
				assert.Equal(t, cards[i].ImageVersion, card.ImageVersion)
				assert.Equal(t, cards[i].Name, card.Name)
				assert.Equal(t, cards[i].CreatedBy, card.CreatedBy)
				assert.Equal(t, cards[i].UpdatedBy, card.UpdatedBy)
			}
		})
	}
}
