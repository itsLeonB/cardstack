package repository

import (
	"context"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

var rawColumn = regexp.MustCompile(`\braw\b`)

// selectsRaw is true for a query that names the raw column or reads every
// column with SELECT *, which includes it.
func selectsRaw(sql string) bool {
	return rawColumn.MatchString(sql) || strings.Contains(sql, "SELECT *")
}

// captureSQL records the SQL of every query run on db from now on.
func captureSQL(t *testing.T, db *gorm.DB) *[]string {
	t.Helper()

	var statements []string
	require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:capture_sql", func(tx *gorm.DB) {
		statements = append(statements, tx.Statement.SQL.String())
	}))
	return &statements
}

// The raw HTML is large and only tools read it, so no query behind a card
// endpoint a user calls may select it. The catalog search, the scan match,
// the inventory list and the inventory's card check cover those endpoints.
func TestUserFacingCardQueriesDoNotSelectRaw(t *testing.T) {
	db := testDB(t)
	ctx := context.Background()
	statements := captureSQL(t, db)

	catalog := NewCatalogRepository(crud.NewRepository[entity.Card](db))
	_, _, err := catalog.SearchCards(ctx, CardFilter{Limit: 10})
	require.NoError(t, err)
	// The inventory list reads the same search with a Collection filter.
	_, _, err = catalog.SearchCards(ctx, CardFilter{CollectionID: uuid.New(), Limit: 10})
	require.NoError(t, err)
	_, err = NewMatchRepository(crud.NewRepository[entity.Card](db)).CardsByIDs(ctx, []uuid.UUID{uuid.New()})
	require.NoError(t, err)
	_, err = NewCardRepository(crud.NewRepository[entity.Card](db)).Exists(ctx, uuid.New())
	require.NoError(t, err)

	require.NotEmpty(t, *statements, "the queries ran through the capture")
	for _, sql := range *statements {
		assert.False(t, selectsRaw(sql), sql)
	}
}

// Control: a plain row read is SELECT * and so selects raw, which selectsRaw
// must catch.
func TestRawColumnCheckCatchesARowRead(t *testing.T) {
	db := testDB(t)
	statements := captureSQL(t, db)

	_, err := crud.NewRepository[entity.Card](db).FindAll(context.Background(), crud.Specification[entity.Card]{
		Model: entity.Card{ExpansionSetID: uuid.New()},
	})
	require.NoError(t, err)

	require.NotEmpty(t, *statements)
	assert.True(t, selectsRaw((*statements)[len(*statements)-1]))
}

func TestBinderPageDoesNotLoadSourceHTML(t *testing.T) {
	testDB(t)
	db, received := transferDB(t)
	db = db.Begin()
	require.NoError(t, db.Error)
	// Roll back before testing cancels t.Context() for cleanup.
	defer func() { require.NoError(t, db.Rollback().Error) }()
	fixture := newCatalogFixture(t, db)
	set := fixture.newExpansionSet(t, db, nil, nil)
	binder, leaf := newBinderWithLeaf(t, db, "Transfer Test")
	cards := make(map[uuid.UUID]entity.Card)
	for i := range 100 {
		card := fixture.newCard(t, db, set.ID, func(c *entity.Card) {
			c.LocalID = fmt.Sprintf("%03d", i+1)
			c.Raw = strings.Repeat("x", 20*1024)
			c.ImageKey = fmt.Sprintf("cards/%03d.webp", i+1)
			c.Illustrator = "Binder artist"
			c.Tags = append(c.Tags, "ex")
		})
		cards[card.ID] = card
		if i < 9 {
			placeSlotRow(t, db, binder, leaf, i/3+1, i%3+1, &card.ID, false)
		}
	}
	repo := NewBinderSlotRepository(crud.NewRepository[entity.BinderSlot](db))
	_, err := repo.ListSlotsOnPage(t.Context(), leaf.ID, "front", false)
	require.NoError(t, err)
	received.Store(0)
	slots, err := repo.ListSlotsOnPage(t.Context(), leaf.ID, "front", false)
	require.NoError(t, err)
	bytes := received.Load()
	t.Logf("PostgreSQL received bytes=%d for nine Slots in a 100-Card catalog", bytes)
	assert.Positive(t, bytes)
	assert.Less(t, bytes, int64(20000), "neither the page's nor unrelated Cards' source HTML should cross this boundary")
	require.Len(t, slots, 9)
	for _, slot := range slots {
		require.NotNil(t, slot.CardID)
		card := cards[*slot.CardID]
		assert.Equal(t, card.ID, slot.Card.ID)
		assert.Equal(t, card.LocalID, slot.Card.LocalID)
		assert.Equal(t, card.Name, slot.Card.Name)
		assert.Equal(t, card.Category, slot.Card.Category)
		assert.Equal(t, card.Tags, slot.Card.Tags)
		assert.Equal(t, card.Illustrator, slot.Card.Illustrator)
		assert.Equal(t, card.ImageKey, slot.Card.ImageKey)
		assert.Equal(t, fixture.rarity.ID, slot.Card.Rarity.ID)
		assert.Equal(t, fixture.rarity.Code, slot.Card.Rarity.Code)
		assert.Equal(t, fixture.rarity.Name, slot.Card.Rarity.Name)
		assert.Equal(t, set.ID, slot.Card.ExpansionSet.ID)
		assert.Equal(t, set.Name, slot.Card.ExpansionSet.Name)
		assert.Equal(t, set.Code, slot.Card.ExpansionSet.Code)
		assert.Empty(t, slot.Card.Raw)
	}
}

func TestAdminCardDisplayDoesNotLoadSourceHTML(t *testing.T) {
	testDB(t)
	db, received := transferDB(t)
	db = db.Begin()
	require.NoError(t, db.Error)
	// Roll back before testing cancels t.Context() for cleanup.
	defer func() { require.NoError(t, db.Rollback().Error) }()
	fixture := newCatalogFixture(t, db)
	set := fixture.newExpansionSet(t, db, nil, nil)
	card := fixture.newCard(t, db, set.ID, func(c *entity.Card) {
		c.Raw = strings.Repeat("x", 20*1024)
		c.ImageKey = "cards/admin.webp"
		c.Illustrator = "Admin artist"
		c.Tags = append(c.Tags, "ex")
	})
	otherSet := fixture.newExpansionSet(t, db, nil, nil)
	fixture.newCard(t, db, otherSet.ID, nil)
	repo := NewCardRepository(crud.NewRepository[entity.Card](db))
	_, err := repo.FindForDisplay(t.Context(), set.ID, card.LocalID)
	require.NoError(t, err)
	received.Store(0)
	result, err := repo.FindForDisplay(t.Context(), set.ID, card.LocalID)
	require.NoError(t, err)
	bytes := received.Load()
	t.Logf("PostgreSQL received bytes=%d for one Admin Card with 20480 raw bytes", bytes)
	assert.Positive(t, bytes)
	assert.Less(t, bytes, int64(5000), "display must not transfer the Card source page")
	assert.Empty(t, result.Raw)
	assert.Equal(t, card.ID, result.ID)
	assert.Equal(t, card.ExpansionSetID, result.ExpansionSetID)
	assert.Equal(t, card.LocalID, result.LocalID)
	assert.Equal(t, card.Name, result.Name)
	assert.Equal(t, card.Category, result.Category)
	assert.Equal(t, card.Tags, result.Tags)
	assert.Equal(t, card.RarityID, result.RarityID)
	assert.Equal(t, card.Illustrator, result.Illustrator)
	assert.Equal(t, card.ImageKey, result.ImageKey)
	missing, err := repo.FindForDisplay(t.Context(), set.ID, "missing")
	require.NoError(t, err)
	assert.True(t, missing.IsZero())
}

func TestCatalogImageCountsDoNotLoadSourceHTML(t *testing.T) {
	testDB(t)
	db, received := transferDB(t)
	db = db.Begin()
	require.NoError(t, db.Error)
	defer func() { require.NoError(t, db.Rollback().Error) }()
	fixture := newCatalogFixture(t, db)
	set := fixture.newExpansionSet(t, db, nil, nil)
	for i := range 20 {
		card := fixture.newCard(t, db, set.ID, func(c *entity.Card) {
			c.LocalID = fmt.Sprintf("%03d", i+1)
			c.Raw = strings.Repeat("x", 20*1024)
		})
		record := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: card.ID.String(), Number: card.LocalID, ExpansionSetID: set.ID, CardID: &card.ID, AcceptedNumber: card.LocalID, AcceptedExpansionSetID: &set.ID, ObservedCard: card}
		require.NoError(t, db.Create(&record).Error)
	}
	repo := NewCardRepository(crud.NewRepository[entity.Card](db))
	_, err := repo.ImageReportCounts(t.Context())
	require.NoError(t, err)
	received.Store(0)
	counts, err := repo.ImageReportCounts(t.Context())
	require.NoError(t, err)
	bytes := received.Load()
	t.Logf("PostgreSQL received bytes=%d for image counts with 20 Cards and Source records", bytes)
	assert.Positive(t, bytes)
	assert.Less(t, bytes, int64(2000), "only aggregate counts should cross this boundary")
	assert.GreaterOrEqual(t, counts.Uncovered, int64(20))
	assert.GreaterOrEqual(t, counts.Unknown, int64(20))
}

type transferCountingConn struct {
	net.Conn
	received *atomic.Int64
}

func (c transferCountingConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	c.received.Add(int64(n))
	return n, err
}

func transferDB(t *testing.T) (*gorm.DB, *atomic.Int64) {
	t.Helper()
	config, err := pgx.ParseConfig("host=" + envOr("DB_HOST", "localhost") +
		" port=" + envOr("DB_PORT", "5432") +
		" user=" + envOr("DB_USER", "cardstack") +
		" password=" + envOr("DB_PASSWORD", "cardstack") +
		" dbname=" + envOr("DB_NAME", "cardstack") + " sslmode=disable")
	require.NoError(t, err)
	var received atomic.Int64
	config.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
	config.DialFunc = func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		return transferCountingConn{Conn: conn, received: &received}, nil
	}
	pool := stdlib.OpenDB(*config)
	pool.SetMaxOpenConns(1)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	db, err := gorm.Open(postgres.New(postgres.Config{Conn: pool}), &gorm.Config{})
	require.NoError(t, err)
	return db.WithContext(t.Context()), &received
}
