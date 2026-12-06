package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm/clause"
)

type CardMergeState struct {
	Cards      []entity.Card
	Sets       []entity.ExpansionSet
	Sources    []entity.CardSourceRecord
	References map[string]int64
	Inventory  []entity.InventoryEntry
	Slots      []entity.BinderSlot
	Wishlist   []entity.WishlistItem
	TradeItems []entity.TradeItem
	Trades     []entity.Trade
}

type CardMergeRepository interface {
	crud.Repository[entity.CardMergeRepair]
	Lock(context.Context) error
	Load(context.Context, []uuid.UUID) (CardMergeState, error)
	Apply(context.Context, entity.Card, entity.Card, []entity.CardSourceRecord) (CardMergeState, error)
}

type cardMergeRepository struct {
	crud.Repository[entity.CardMergeRepair]
	cards   crud.Repository[entity.Card]
	sources crud.Repository[entity.CardSourceRecord]
}

func NewCardMergeRepository(base crud.Repository[entity.CardMergeRepair], cards crud.Repository[entity.Card], sources crud.Repository[entity.CardSourceRecord]) CardMergeRepository {
	return &cardMergeRepository{base, cards, sources}
}

func (r *cardMergeRepository) Lock(ctx context.Context) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	// Trade execution locks its Trade before reading holdings. Stop it before taking Collection locks.
	if err := db.Exec(`LOCK TABLE trades IN EXCLUSIVE MODE`).Error; err != nil {
		return ungerr.Wrap(err, "locking merge Trades")
	}
	// Stop Collection writers before their read phase; a Slot clear can otherwise reconcile a retired Card.
	if err := db.Exec(`LOCK TABLE collections IN EXCLUSIVE MODE`).Error; err != nil {
		return ungerr.Wrap(err, "locking merge Collections")
	}
	// JSON manifests and scan detections have no Card FK. Lock their writers too, before taking row locks.
	// shortcut: brief table locks serialize catalog writes, use shared per-Card writer locks if merge volume grows.
	if err := db.Exec(`LOCK TABLE expansion_sets, cards, card_source_records, collection_layouts, binder_leaves, inventory_entries, binder_slots,
 wishlist_items, trade_items, scan_feedback, card_embeddings, embedding_batches, embedding_batch_cards,
 card_merge_repairs IN SHARE ROW EXCLUSIVE MODE`).Error; err != nil {
		return ungerr.Wrap(err, "locking Card merge state")
	}
	return nil
}

func (r *cardMergeRepository) Load(ctx context.Context, ids []uuid.UUID) (CardMergeState, error) {
	state := CardMergeState{References: map[string]int64{}}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return state, err
	}
	if err := db.Where("id IN ?", ids).Order("id").Clauses(clause.Locking{Strength: "UPDATE"}).Find(&state.Cards).Error; err != nil {
		return state, ungerr.Wrap(err, "reading merge Cards")
	}
	if len(state.Cards) != 2 {
		return state, ungerr.NotFoundError("merge Card not found")
	}
	setIDs := []uuid.UUID{state.Cards[0].ExpansionSetID, state.Cards[1].ExpansionSetID}
	if err := db.Where("id IN ?", setIDs).Order("id").Find(&state.Sets).Error; err != nil {
		return state, ungerr.Wrap(err, "reading merge Expansion Sets")
	}
	candidateA := `[{"cardId":"` + ids[0].String() + `"}]`
	candidateB := `[{"cardId":"` + ids[1].String() + `"}]`
	if err := db.Preload("Card").Where("card_id IN ? OR decision_card_id IN ? OR candidates @> ?::jsonb OR candidates @> ?::jsonb", ids, ids, candidateA, candidateB).Order("id").Find(&state.Sources).Error; err != nil {
		return state, ungerr.Wrap(err, "reading merge source evidence")
	}
	for _, table := range []string{"card_embeddings", "embedding_batch_cards"} {
		var count int64
		if err := db.Table(table).Where("card_id IN ?", ids).Count(&count).Error; err != nil {
			return state, ungerr.Wrap(err, "counting merge references")
		}
		state.References[table] = count
	}
	// Detection candidates and reprints retain Card IDs even when the final choice is empty.
	var feedback int64
	if err := db.Raw(`SELECT count(*) FROM scan_feedback WHERE card_id IN ? OR detection::text ILIKE ? OR detection::text ILIKE ?`, ids, "%"+ids[0].String()+"%", "%"+ids[1].String()+"%").Scan(&feedback).Error; err != nil {
		return state, ungerr.Wrap(err, "counting scan merge references")
	}
	state.References["scan_feedback"] = feedback
	var batches int64
	if err := db.Raw(`SELECT count(*) FROM embedding_batches WHERE jsonb_exists_any(manifest,ARRAY[?,?]) OR jsonb_exists_any(image_versions,ARRAY[?,?]) OR jsonb_exists_any(outcomes,ARRAY[?,?]) OR (state NOT IN ('collected','failed') AND manifest = '{}'::jsonb AND image_versions = '{}'::jsonb AND NOT EXISTS (SELECT 1 FROM embedding_batch_cards WHERE batch_id = embedding_batches.id))`, ids[0].String(), ids[1].String(), ids[0].String(), ids[1].String(), ids[0].String(), ids[1].String()).Scan(&batches).Error; err != nil {
		return state, ungerr.Wrap(err, "counting paid merge work")
	}
	state.References["embedding_batches"] = batches
	if err := r.loadHoldings(ctx, ids, &state); err != nil {
		return state, err
	}
	if err := r.loadTrades(ctx, ids, &state); err != nil {
		return state, err
	}
	return state, nil
}

func (r *cardMergeRepository) Apply(ctx context.Context, survivor, retired entity.Card, sources []entity.CardSourceRecord) (CardMergeState, error) {
	after := CardMergeState{References: map[string]int64{}}
	if err := r.mergeHoldings(ctx, survivor.ID, retired.ID); err != nil {
		return after, err
	}
	if err := r.mergeTrades(ctx, survivor.ID, retired.ID); err != nil {
		return after, err
	}
	if err := r.loadHoldings(ctx, []uuid.UUID{survivor.ID}, &after); err != nil {
		return after, err
	}
	if err := r.loadTrades(ctx, []uuid.UUID{survivor.ID}, &after); err != nil {
		return after, err
	}
	for i := range sources {
		source := &sources[i]
		if source.CardID != nil && *source.CardID == retired.ID {
			source.CardID = &survivor.ID
		}
		if source.DecisionCardID != nil && *source.DecisionCardID == retired.ID {
			source.DecisionCardID = &survivor.ID
		}
		for j := range source.Candidates {
			if source.Candidates[j].CardID != nil && *source.Candidates[j].CardID == retired.ID {
				source.Candidates[j].CardID = &survivor.ID
			}
		}
		if source.Reason == "card-merge-required" && source.CardID != nil && source.DecisionCardID != nil && *source.CardID == *source.DecisionCardID {
			source.Reason = ""
		}
		write := *source
		// The preloaded Card is evidence, not an association to save over the merged values.
		write.Card = nil
		saved, err := r.sources.Update(ctx, write)
		if err != nil {
			return after, err
		}
		saved.Card = source.Card
		*source = saved
	}
	var err error
	survivor, err = r.cards.Update(ctx, survivor)
	if err != nil {
		return after, err
	}
	// Every unsupported reference was checked for both Cards under the writer locks.
	if err := r.cards.Delete(ctx, retired); err != nil {
		return after, err
	}
	for i := range sources {
		if sources[i].CardID != nil && *sources[i].CardID == survivor.ID {
			sources[i].Card = &survivor
		}
	}
	after.Cards, after.Sources = []entity.Card{survivor}, sources
	return after, nil
}

// Holdings stay in repair evidence and the fingerprint, never in the Admin response.
func (r *cardMergeRepository) loadHoldings(ctx context.Context, ids []uuid.UUID, state *CardMergeState) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	// crud.Specification cannot express the multi-Card IN filter.
	for _, rows := range []any{&state.Inventory, &state.Slots, &state.Wishlist} {
		if err := db.Where("card_id IN ?", ids).Order("id").Find(rows).Error; err != nil {
			return ungerr.Wrap(err, "reading merge holdings evidence")
		}
	}
	state.References["inventory_entries"] = int64(len(state.Inventory))
	state.References["binder_slots"] = int64(len(state.Slots))
	state.References["wishlist_items"] = int64(len(state.Wishlist))
	return nil
}

func (r *cardMergeRepository) mergeHoldings(ctx context.Context, survivor, retired uuid.UUID) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	// PostgreSQL sums in bigint and rejects an out-of-range integer cast; the whole merge rolls back.
	if err := db.Exec(`INSERT INTO inventory_entries (collection_id, card_id, quantity)
 SELECT collection_id, ?, sum(quantity)::integer FROM inventory_entries e
 WHERE card_id IN ? AND NOT EXISTS (SELECT 1 FROM collection_layouts l WHERE l.collection_id = e.collection_id)
 GROUP BY collection_id
 ON CONFLICT (collection_id, card_id) DO UPDATE SET quantity = EXCLUDED.quantity, updated_at = now()`, survivor, []uuid.UUID{survivor, retired}).Error; err != nil {
		return ungerr.Wrap(err, "combining merge Inventory Entries")
	}
	if err := db.Exec(`UPDATE binder_slots SET card_id = ?, updated_at = now() WHERE card_id = ?`, survivor, retired).Error; err != nil {
		return ungerr.Wrap(err, "moving merge binder Slots")
	}
	// Binder entries are a view of Slots, not extra copies to add to the Slot count.
	if err := db.Exec(`INSERT INTO inventory_entries (collection_id, card_id, quantity)
 SELECT collection_id, ?, count(*)::integer FROM binder_slots WHERE card_id = ? GROUP BY collection_id
 ON CONFLICT (collection_id, card_id) DO UPDATE SET quantity = EXCLUDED.quantity, updated_at = now()`, survivor, survivor).Error; err != nil {
		return ungerr.Wrap(err, "deriving merge binder quantities")
	}
	if err := db.Exec(`DELETE FROM inventory_entries e WHERE card_id = ? OR (card_id = ?
 AND EXISTS (SELECT 1 FROM collection_layouts l WHERE l.collection_id = e.collection_id)
 AND NOT EXISTS (SELECT 1 FROM binder_slots s WHERE s.collection_id = e.collection_id AND s.card_id = ?))`, retired, survivor, survivor).Error; err != nil {
		return ungerr.Wrap(err, "removing combined merge Inventory Entries")
	}
	if err := db.Exec(`INSERT INTO wishlist_items (profile_id, card_id, wanted_quantity)
 SELECT profile_id, ?, sum(wanted_quantity)::integer FROM wishlist_items WHERE card_id IN ? GROUP BY profile_id
 ON CONFLICT (profile_id, card_id) DO UPDATE SET wanted_quantity = EXCLUDED.wanted_quantity, updated_at = now()`, survivor, []uuid.UUID{survivor, retired}).Error; err != nil {
		return ungerr.Wrap(err, "combining merge wishlist requests")
	}
	if err := db.Exec(`DELETE FROM wishlist_items WHERE card_id = ?`, retired).Error; err != nil {
		return ungerr.Wrap(err, "removing combined merge wishlist requests")
	}
	return nil
}

func (r *cardMergeRepository) loadTrades(ctx context.Context, ids []uuid.UUID, state *CardMergeState) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	// crud.Specification cannot express the multi-Card IN filter or its related Trade selection.
	if err := db.Where("card_id IN ?", ids).Order("id").Find(&state.TradeItems).Error; err != nil {
		return ungerr.Wrap(err, "reading merge Trade items")
	}
	if err := db.Where("id IN (SELECT trade_id FROM trade_items WHERE card_id IN ?)", ids).Order("id").Find(&state.Trades).Error; err != nil {
		return ungerr.Wrap(err, "reading merge Trades")
	}
	state.References["trade_items"] = int64(len(state.TradeItems))
	return nil
}

func (r *cardMergeRepository) mergeTrades(ctx context.Context, survivor, retired uuid.UUID) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	// Only equal, non-null source Collections collide; preserve unknown sources as separate offers.
	if err := db.Exec(`UPDATE trade_items s SET quantity = (s.quantity::bigint + r.quantity)::integer, updated_at = now()
 FROM trade_items r WHERE s.card_id = ? AND r.card_id = ? AND s.trade_id = r.trade_id
 AND s.side = r.side AND s.source_collection_id = r.source_collection_id`, survivor, retired).Error; err != nil {
		return ungerr.Wrap(err, "combining merge Trade quantities")
	}
	if err := db.Exec(`DELETE FROM trade_items r USING trade_items s
 WHERE r.card_id = ? AND s.card_id = ? AND r.trade_id = s.trade_id
 AND r.side = s.side AND r.source_collection_id = s.source_collection_id`, retired, survivor).Error; err != nil {
		return ungerr.Wrap(err, "removing combined merge Trade items")
	}
	if err := db.Exec(`UPDATE trade_items SET card_id = ?, updated_at = now() WHERE card_id = ?`, survivor, retired).Error; err != nil {
		return ungerr.Wrap(err, "moving merge Trade references")
	}
	return nil
}
