package repository

import (
	"context"

	"github.com/google/uuid"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ungerr"
)

func (r *cardMergeRepository) mergeEvidence(ctx context.Context, survivor, retired entity.Card) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	// Rewrite only whole UUID strings; keep photo keys, owners, scores and review state unchanged.
	if err := db.Exec(`UPDATE scan_feedback SET
 card_id = CASE WHEN card_id = ? THEN ? ELSE card_id END,
 detection = regexp_replace(detection::text, ?, ?, 'gi')::jsonb
 WHERE card_id = ? OR detection::text ILIKE ?`, retired.ID, survivor.ID,
		`"`+retired.ID.String()+`"`, `"`+survivor.ID.String()+`"`, retired.ID, "%"+retired.ID.String()+"%").Error; err != nil {
		return ungerr.Wrap(err, "moving scan merge evidence")
	}
	// A version alone is not image identity, especially for legacy empty versions.
	if err := db.Exec(`DELETE FROM card_embeddings ce USING cards c
 WHERE ce.card_id = c.id AND c.id IN ? AND ce.source = 'catalog'
 AND (c.image_key = '' OR c.image_key <> ? OR c.image_version <> ? OR ce.image_version <> ?
 OR (c.image_upload_pending AND c.image_key = 'cards/' || c.id::text))`,
		[]any{survivor.ID, retired.ID}, survivor.ImageKey, survivor.ImageVersion, survivor.ImageVersion).Error; err != nil {
		return ungerr.Wrap(err, "removing unrelated catalog embeddings")
	}
	// Both remaining canonical vectors describe the same image/model; retain the survivor's row.
	if err := db.Exec(`DELETE FROM card_embeddings retired USING card_embeddings survivor
 WHERE retired.card_id = ? AND survivor.card_id = ?
 AND retired.model = survivor.model AND retired.source = survivor.source`, retired.ID, survivor.ID).Error; err != nil {
		return ungerr.Wrap(err, "resolving merge embedding collisions")
	}
	if err := db.Model(&entity.CardEmbedding{}).Where("card_id = ?", retired.ID).Update("card_id", survivor.ID).Error; err != nil {
		return ungerr.Wrap(err, "moving merge embeddings")
	}
	if err := db.Model(&entity.EmbeddingBatchCard{}).Where("card_id = ?", retired.ID).Update("card_id", survivor.ID).Error; err != nil {
		return ungerr.Wrap(err, "moving completed batch associations")
	}
	return nil
}

func (r *cardMergeRepository) loadEvidence(ctx context.Context, ids []uuid.UUID, state *CardMergeState) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	if err := db.Where("card_id IN ?", ids).Order("id").Find(&state.Embeddings).Error; err != nil {
		return ungerr.Wrap(err, "reading merge embeddings")
	}
	if err := db.Where(`card_id IN ? OR detection::text ILIKE ? OR detection::text ILIKE ?`, ids, "%"+ids[0].String()+"%", "%"+ids[len(ids)-1].String()+"%").Order("id").Find(&state.Feedback).Error; err != nil {
		return ungerr.Wrap(err, "reading scan merge evidence")
	}
	if err := db.Where("card_id IN ?", ids).Order("batch_id, request_card_id").Find(&state.BatchCards).Error; err != nil {
		return ungerr.Wrap(err, "reading merge batch associations")
	}
	if err := db.Where(`id IN (SELECT batch_id FROM embedding_batch_cards WHERE card_id IN ?)
 OR jsonb_exists_any(manifest, ARRAY[?,?]) OR jsonb_exists_any(image_versions, ARRAY[?,?]) OR jsonb_exists_any(outcomes, ARRAY[?,?])
 OR (state NOT IN ('collected','failed') AND manifest = '{}'::jsonb AND image_versions = '{}'::jsonb
 AND NOT EXISTS (SELECT 1 FROM embedding_batch_cards WHERE batch_id = embedding_batches.id))`, ids,
		ids[0].String(), ids[len(ids)-1].String(), ids[0].String(), ids[len(ids)-1].String(), ids[0].String(), ids[len(ids)-1].String()).Order("id").Find(&state.Batches).Error; err != nil {
		return ungerr.Wrap(err, "reading paid merge evidence")
	}
	state.References["scan_feedback"] = int64(len(state.Feedback))
	state.References["card_embeddings"] = int64(len(state.Embeddings))
	state.References["embedding_batch_cards"] = int64(len(state.BatchCards))
	state.References["embedding_batches"] = int64(len(state.Batches))
	for _, batch := range state.Batches {
		if unfinishedMergeBatch(batch, state.BatchCards) {
			state.References["unfinished_embedding_batches"]++
		}
	}
	return nil
}

func unfinishedMergeBatch(batch entity.EmbeddingBatch, links []entity.EmbeddingBatchCard) bool {
	if batch.State == entity.EmbeddingBatchFailed {
		return false
	}
	if batch.State != entity.EmbeddingBatchCollected || batch.CollectedAt == nil {
		return true
	}
	requests := map[string]bool{}
	for id := range batch.Manifest {
		requests[id] = true
	}
	for id := range batch.ImageVersions {
		requests[id] = true
	}
	for _, link := range links {
		if link.BatchID == batch.ID {
			requests[link.RequestCardID.String()] = true
		}
	}
	for id := range batch.Outcomes {
		requests[id] = true
	}
	for id := range requests {
		switch batch.Outcomes[id] {
		case "success", "failed", "missing", "obsolete":
		default:
			return true
		}
	}
	return len(requests) == 0
}
