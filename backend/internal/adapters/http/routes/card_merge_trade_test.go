package routes

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/provider"
	"github.com/itsLeonB/ungerr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCardMerge_PreservesTradeOffersAndExecution(t *testing.T) {
	for _, status := range []entity.TradeStatus{entity.TradeStatusOpen, entity.TradeStatusNegotiating, entity.TradeStatusLocked} {
		t.Run(string(status), func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			owner, ownerID := feedbackCaller(t, api)
			participant, participantID := feedbackCaller(t, api)
			first := tradeCollection(t, api, owner, "First source")
			second := tradeCollection(t, api, owner, "Second source")
			other := tradeCollection(t, api, participant, "Other side")
			for _, row := range []entity.InventoryEntry{
				{CollectionID: uuid.MustParse(first), CardID: a.ID, Quantity: 3},
				{CollectionID: uuid.MustParse(first), CardID: b.ID, Quantity: 2},
				{CollectionID: uuid.MustParse(second), CardID: b.ID, Quantity: 4},
				{CollectionID: uuid.MustParse(other), CardID: b.ID, Quantity: 1},
			} {
				require.NoError(t, api.db.Create(&row).Error)
			}
			ds := &provider.DataSources{Gorm: api.db}
			images := mapper.NewImageHost(testImageBase)
			trades := provider.ProvideTradeService(ds, images)
			merges := provider.ProvideCardMergeService(ds, images)
			ctx := t.Context()
			created, err := trades.Create(ctx, dto.TradeCreateRequest{ProfileID: uuid.MustParse(ownerID)})
			require.NoError(t, err)
			ownerLookup := dto.TradeLookup{Slug: created.Slug, ProfileID: uuid.MustParse(ownerID)}
			otherLookup := dto.TradeLookup{Slug: created.Slug, ProfileID: uuid.MustParse(participantID)}
			if status != entity.TradeStatusOpen {
				_, err = trades.Join(ctx, dto.TradeJoinRequest{Slug: created.Slug, ProfileID: otherLookup.ProfileID})
				require.NoError(t, err)
				for _, item := range []dto.TradeItemRequest{
					{Slug: created.Slug, ProfileID: ownerLookup.ProfileID, CardID: a.ID, SourceCollectionID: uuid.MustParse(first), Quantity: 3},
					{Slug: created.Slug, ProfileID: ownerLookup.ProfileID, CardID: b.ID, SourceCollectionID: uuid.MustParse(first), Quantity: 2},
					{Slug: created.Slug, ProfileID: ownerLookup.ProfileID, CardID: b.ID, SourceCollectionID: uuid.MustParse(second), Quantity: 4},
					{Slug: created.Slug, ProfileID: otherLookup.ProfileID, CardID: b.ID, SourceCollectionID: uuid.MustParse(other), Quantity: 1},
				} {
					_, err = trades.AddItem(ctx, item)
					require.NoError(t, err)
				}
			} else {
				// Open Trades cannot add offers through the API; retain a legacy reference too.
				var trade entity.Trade
				require.NoError(t, api.db.Where("slug = ?", created.Slug).First(&trade).Error)
				source := uuid.MustParse(first)
				require.NoError(t, api.db.Create(&[]entity.TradeItem{
					{TradeID: trade.ID, Side: entity.SideOwner, CardID: b.ID, SourceCollectionID: &source, Quantity: 2},
					{TradeID: trade.ID, Side: entity.SideOwner, CardID: a.ID, Quantity: 1},
					{TradeID: trade.ID, Side: entity.SideOwner, CardID: b.ID, Quantity: 2},
					{TradeID: trade.ID, Side: entity.SideOwner, CardID: b.ID, Quantity: 3},
				}).Error)
			}
			before, err := trades.Get(ctx, ownerLookup)
			require.NoError(t, err)
			if status == entity.TradeStatusLocked {
				_, err = trades.Accept(ctx, dto.TradeAcceptRequest{Slug: created.Slug, ProfileID: ownerLookup.ProfileID, Revision: before.Revision})
				require.NoError(t, err)
				_, err = trades.Accept(ctx, dto.TradeAcceptRequest{Slug: created.Slug, ProfileID: otherLookup.ProfileID, Revision: before.Revision})
				require.NoError(t, err)
				before, err = trades.Confirm(ctx, dto.TradeConfirmRequest(ownerLookup))
				require.NoError(t, err)
			}
			req := dto.CardMergeRequest{CardAID: a.ID, CardBID: b.ID}
			preview, err := merges.Preview(ctx, req)
			require.NoError(t, err)
			require.Empty(t, preview.BlockedReasons)
			for _, private := range []string{ownerID, participantID, first, second, other, created.Slug} {
				assert.NotContains(t, string(mustJSON(t, preview)), private)
			}
			_, err = merges.Confirm(ctx, dto.CardMergeConfirmation{CardAID: a.ID, CardBID: b.ID, PreviewToken: preview.PreviewToken, SamePrintConfirmed: true})
			require.NoError(t, err)
			after, err := trades.Get(ctx, ownerLookup)
			require.NoError(t, err)
			assert.Equal(t, status, after.Status)
			assert.Equal(t, before.Revision, after.Revision)
			assert.Equal(t, before.Accepted, after.Accepted)
			assert.Equal(t, before.OtherAccepted, after.OtherAccepted)
			assert.Equal(t, before.Confirmed, after.Confirmed)
			if status == entity.TradeStatusOpen {
				require.Len(t, after.OwnerItems, 4)
				total := 0
				for _, item := range after.OwnerItems {
					assert.Equal(t, a.ID, item.Card.ID)
					total += item.Quantity
				}
				assert.Equal(t, 8, total)
				return
			}
			assert.EqualValues(t, 4, preview.ReferenceCounts["trade_items"])
			require.Len(t, after.OwnerItems, 2)
			quantities := map[string]int{}
			for _, item := range after.OwnerItems {
				assert.Equal(t, a.ID, item.Card.ID)
				require.NotNil(t, item.Collection)
				quantities[*item.Collection] = item.Quantity
				assert.False(t, item.Short)
			}
			assert.Equal(t, map[string]int{"First source": 5, "Second source": 4}, quantities)
			require.Len(t, after.OtherItems, 1)
			assert.Equal(t, a.ID, after.OtherItems[0].Card.ID)
			assert.Equal(t, 1, after.OtherItems[0].Quantity)
			if status == entity.TradeStatusNegotiating {
				_, err = trades.Accept(ctx, dto.TradeAcceptRequest{Slug: created.Slug, ProfileID: ownerLookup.ProfileID, Revision: before.Revision})
				require.NoError(t, err)
				_, err = trades.Accept(ctx, dto.TradeAcceptRequest{Slug: created.Slug, ProfileID: otherLookup.ProfileID, Revision: before.Revision})
				require.NoError(t, err)
				_, err = trades.Confirm(ctx, dto.TradeConfirmRequest(ownerLookup))
				require.NoError(t, err)
			}
			executed, err := trades.Confirm(ctx, dto.TradeConfirmRequest(otherLookup))
			require.NoError(t, err)
			assert.Equal(t, entity.TradeStatusExecuted, executed.Status)
			assert.Equal(t, 1, masterQuantity(t, api, owner, a.ID))
			assert.Equal(t, 9, masterQuantity(t, api, participant, a.ID))
			assert.Empty(t, tradeEntryQuantities(t, api, owner, first))
			assert.Empty(t, tradeEntryQuantities(t, api, owner, second))
			assert.Empty(t, tradeEntryQuantities(t, api, participant, other))
		})
	}
}

func TestCardMerge_TradeFailuresPreserveTheWholeOffer(t *testing.T) {
	for _, failure := range []string{"history", "overflow", "stale_quantity", "stale_acceptance"} {
		t.Run(failure, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			a, b := mergePair(t, api, c)
			owner, profile := feedbackCaller(t, api)
			source := uuid.MustParse(tradeCollection(t, api, owner, "Source"))
			require.NoError(t, api.db.Create(&[]entity.InventoryEntry{{CollectionID: source, CardID: a.ID, Quantity: 3}, {CollectionID: source, CardID: b.ID, Quantity: 2}}).Error)
			trade := entity.Trade{Slug: uuid.NewString(), OwnerProfileID: uuid.MustParse(profile), Status: entity.TradeStatusOpen}
			require.NoError(t, api.db.Create(&trade).Error)
			quantity := 3
			if failure == "overflow" {
				quantity = 2147483647
			}
			require.NoError(t, api.db.Create(&[]entity.TradeItem{
				{TradeID: trade.ID, Side: entity.SideOwner, CardID: a.ID, SourceCollectionID: &source, Quantity: quantity},
				{TradeID: trade.ID, Side: entity.SideOwner, CardID: b.ID, SourceCollectionID: &source, Quantity: 2},
			}).Error)
			ds := &provider.DataSources{Gorm: api.db}
			images := mapper.NewImageHost(testImageBase)
			merges, trades := provider.ProvideCardMergeService(ds, images), provider.ProvideTradeService(ds, images)
			lookup := dto.TradeLookup{Slug: trade.Slug, ProfileID: trade.OwnerProfileID}
			before, err := trades.Get(t.Context(), lookup)
			require.NoError(t, err)
			preview, err := merges.Preview(t.Context(), dto.CardMergeRequest{CardAID: a.ID, CardBID: b.ID})
			require.NoError(t, err)
			if failure == "overflow" {
				require.Contains(t, preview.BlockedReasons, "Trade quantities exceed the supported range")
			} else {
				require.Empty(t, preview.BlockedReasons)
			}
			switch failure {
			case "history":
				require.NoError(t, api.db.Exec("ALTER TABLE card_merge_repairs ADD CONSTRAINT test_trade_merge_history CHECK (completed_at IS NULL)").Error)
				t.Cleanup(func() {
					require.NoError(t, api.db.Exec("ALTER TABLE card_merge_repairs DROP CONSTRAINT IF EXISTS test_trade_merge_history").Error)
				})
			case "stale_quantity":
				require.NoError(t, api.db.Model(&entity.TradeItem{}).Where("trade_id = ? AND card_id = ?", trade.ID, b.ID).Update("quantity", 1).Error)
				before, err = trades.Get(t.Context(), lookup)
				require.NoError(t, err)
			case "stale_acceptance":
				require.NoError(t, api.db.Model(&entity.Trade{}).Where("id = ?", trade.ID).Update("owner_accepted_at", time.Now()).Error)
				before, err = trades.Get(t.Context(), lookup)
				require.NoError(t, err)
			}
			confirmation := dto.CardMergeConfirmation{CardAID: a.ID, CardBID: b.ID, PreviewToken: preview.PreviewToken, SamePrintConfirmed: true}
			_, err = merges.Confirm(t.Context(), confirmation)
			require.Error(t, err)
			after, err := trades.Get(t.Context(), lookup)
			require.NoError(t, err)
			assert.Equal(t, before, after)
			assert.Equal(t, a, api.cardRow(t, a.ID))
			assert.Equal(t, b, api.cardRow(t, b.ID))
			assert.Equal(t, 3, masterQuantity(t, api, owner, a.ID))
			assert.Equal(t, 2, masterQuantity(t, api, owner, b.ID))
			if failure == "history" {
				require.NoError(t, api.db.Exec("ALTER TABLE card_merge_repairs DROP CONSTRAINT test_trade_merge_history").Error)
				_, err = merges.Confirm(t.Context(), confirmation)
				require.NoError(t, err)
				after, err = trades.Get(t.Context(), lookup)
				require.NoError(t, err)
				require.Len(t, after.OwnerItems, 1)
				assert.Equal(t, 5, after.OwnerItems[0].Quantity)
			}
		})
	}
}

func TestCardMerge_WaitsForTradeExecutionBeforeLockingHoldings(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	a, b := mergePair(t, api, c)
	owner, ownerID := feedbackCaller(t, api)
	participant, participantID := feedbackCaller(t, api)
	source := uuid.MustParse(tradeCollection(t, api, owner, "Source"))
	require.NoError(t, api.db.Create(&entity.InventoryEntry{CollectionID: source, CardID: b.ID, Quantity: 2}).Error)
	now := time.Now().UTC()
	otherID := uuid.MustParse(participantID)
	trade := entity.Trade{Slug: uuid.NewString(), OwnerProfileID: uuid.MustParse(ownerID), ParticipantProfileID: &otherID,
		Status: entity.TradeStatusLocked, OwnerAcceptedAt: &now, ParticipantAcceptedAt: &now, OwnerConfirmedAt: &now}
	require.NoError(t, api.db.Create(&trade).Error)
	require.NoError(t, api.db.Create(&entity.TradeItem{TradeID: trade.ID, Side: entity.SideOwner, CardID: b.ID, SourceCollectionID: &source, Quantity: 2}).Error)
	ds := &provider.DataSources{Gorm: api.db}
	images := mapper.NewImageHost(testImageBase)
	merges, trades := provider.ProvideCardMergeService(ds, images), provider.ProvideTradeService(ds, images)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	preview, err := merges.Preview(ctx, dto.CardMergeRequest{CardAID: a.ID, CardBID: b.ID})
	require.NoError(t, err)
	require.Empty(t, preview.BlockedReasons)
	paused, resume := make(chan int, 1), make(chan struct{})
	var release sync.Once
	var workers sync.WaitGroup
	// Stop execution after it read the offer and holdings, before it writes the inbox.
	require.NoError(t, api.db.Callback().Create().Before("gorm:create").Register("pause-merge-trade-execution", func(tx *gorm.DB) {
		if tx.Statement.Table != "collections" {
			return
		}
		var pid int
		if err := tx.Session(&gorm.Session{NewDB: true}).Raw("SELECT pg_backend_pid()").Scan(&pid).Error; err != nil {
			tx.Error = err
			return
		}
		paused <- pid
		select {
		case <-resume:
		case <-ctx.Done():
			tx.Error = ctx.Err()
		}
	}))
	t.Cleanup(func() { assert.NoError(t, api.db.Callback().Create().Remove("pause-merge-trade-execution")) })
	t.Cleanup(func() {
		release.Do(func() { close(resume) })
		cancel()
		workers.Wait()
	})
	executed := make(chan error, 1)
	workers.Go(func() {
		_, err := trades.Confirm(ctx, dto.TradeConfirmRequest{Slug: trade.Slug, ProfileID: otherID})
		executed <- err
	})
	var writerPID int
	select {
	case writerPID = <-paused:
	case <-ctx.Done():
		t.Fatal("Trade execution did not reach its first write")
	}
	merged := make(chan error, 1)
	workers.Go(func() {
		_, err := merges.Confirm(ctx, dto.CardMergeConfirmation{CardAID: a.ID, CardBID: b.ID, PreviewToken: preview.PreviewToken, SamePrintConfirmed: true})
		merged <- err
	})
	require.Eventually(t, func() bool {
		var waiting int64
		err := api.db.Raw("SELECT count(*) FROM pg_stat_activity WHERE ? = ANY(pg_blocking_pids(pid))", writerPID).Scan(&waiting).Error
		require.NoError(t, err)
		return waiting > 0
	}, 3*time.Second, 10*time.Millisecond)
	release.Do(func() { close(resume) })
	require.NoError(t, <-executed)
	var conflict ungerr.AppError
	require.ErrorAs(t, <-merged, &conflict)
	assert.Equal(t, http.StatusConflict, conflict.HttpStatus())
	assert.Zero(t, masterQuantity(t, api, owner, b.ID))
	assert.Equal(t, 2, masterQuantity(t, api, participant, b.ID))
	preview, err = merges.Preview(ctx, dto.CardMergeRequest{CardAID: a.ID, CardBID: b.ID})
	require.NoError(t, err)
	_, err = merges.Confirm(ctx, dto.CardMergeConfirmation{CardAID: a.ID, CardBID: b.ID, PreviewToken: preview.PreviewToken, SamePrintConfirmed: true})
	require.NoError(t, err)
	view, err := trades.Get(ctx, dto.TradeLookup{Slug: trade.Slug, ProfileID: otherID})
	require.NoError(t, err)
	assert.Equal(t, entity.TradeStatusExecuted, view.Status)
	require.Len(t, view.OwnerItems, 1)
	assert.Equal(t, a.ID, view.OwnerItems[0].Card.ID)
	assert.Equal(t, 2, masterQuantity(t, api, participant, a.ID))
}
