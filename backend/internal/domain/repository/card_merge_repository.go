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
	// JSON manifests and scan detections have no Card FK. Lock their writers too, before taking row locks.
	// shortcut: brief table locks serialize catalog writes, use shared per-Card writer locks if merge volume grows.
	if err := db.Exec(`LOCK TABLE expansion_sets, cards, card_source_records, inventory_entries, binder_slots,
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
	for _, table := range []string{"inventory_entries", "binder_slots", "wishlist_items", "trade_items", "card_embeddings", "embedding_batch_cards"} {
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
	return state, nil
}

func (r *cardMergeRepository) Apply(ctx context.Context, survivor, retired entity.Card, sources []entity.CardSourceRecord) (CardMergeState, error) {
	after := CardMergeState{References: map[string]int64{}}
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
