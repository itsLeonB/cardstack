package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm"
)

type CardSourceRepository interface {
	WithReadSnapshot(context.Context, func(context.Context) error) error
	ListReviewPage(context.Context, dto.CardReviewListRequest) ([]entity.CardSourceRecord, dto.CardReviewMeta, error)
	ListForSelection(context.Context, dto.CardSourceListRequest) ([]entity.CardSourceRecord, error)
	ListNumberIdentities(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	crud.Repository[entity.CardSourceRecord]
	ListForSet(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	ListForComparison(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	ListForCard(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	ListCollectorObservations(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
}

type cardSourceRepository struct {
	crud.Repository[entity.CardSourceRecord]
}

func NewCardSourceRepository(base crud.Repository[entity.CardSourceRecord]) CardSourceRepository {
	return &cardSourceRepository{base}
}

// All statements, including enrichment, must see the same source identities.
func (r *cardSourceRepository) WithReadSnapshot(ctx context.Context, read func(context.Context) error) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	return crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		tx, err := r.GetGormInstance(ctx)
		if err != nil {
			return err
		}
		if err := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY").Error; err != nil {
			return ungerr.Wrap(err, "starting source evidence snapshot")
		}
		return read(ctx)
	})
}

func (r *cardSourceRepository) ListReviewPage(ctx context.Context, req dto.CardReviewListRequest) ([]entity.CardSourceRecord, dto.CardReviewMeta, error) {
	meta := dto.CardReviewMeta{PaginationMeta: dto.PaginationMeta{Page: req.Page, Limit: req.Limit}, Reasons: []string{}, ExpansionSets: []dto.CardReviewSetCount{}}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, meta, err
	}
	// Keep this predicate aligned with CardSourceRecord.HoldReason and RoutineWork.
	const holdReason = "COALESCE(NULLIF(reason, ''), CASE WHEN card_id IS NULL AND accepted_expansion_set_id IS NOT NULL THEN 'linked-card-deleted' ELSE '' END)"
	const pending = holdReason + " NOT IN ('', 'metadata-unavailable', 'comparison-image-unavailable', 'comparison-image-failed')"
	const saved = "decision IN ('same', 'different') AND reason <> 'card-merge-required'"
	// A moved observation belongs to both its current and accepted set, once per set.
	if err := db.Model(&entity.CardSourceRecord{}).
		Joins("CROSS JOIN LATERAL (SELECT card_source_records.expansion_set_id UNION SELECT card_source_records.accepted_expansion_set_id WHERE card_source_records.accepted_expansion_set_id IS NOT NULL) AS review_set(expansion_set_id)").
		Select("review_set.expansion_set_id, count(*) FILTER (WHERE " + pending + ") AS pending, count(*) FILTER (WHERE " + saved + ") AS saved").
		Where("(" + pending + ") OR (" + saved + ")").
		Group("review_set.expansion_set_id").Order("review_set.expansion_set_id").Scan(&meta.ExpansionSets).Error; err != nil {
		return nil, meta, ungerr.Wrap(err, "counting card reviews by expansion set")
	}
	base := db.Model(&entity.CardSourceRecord{})
	var all int64
	if err := base.Where(pending).Count(&all).Error; err != nil {
		return nil, meta, ungerr.Wrap(err, "counting all card reviews")
	}
	meta.PendingAll = int(all)
	scope := func() *gorm.DB {
		query := db.Model(&entity.CardSourceRecord{})
		if req.ExpansionSetID != uuid.Nil {
			query = query.Where("expansion_set_id = ? OR accepted_expansion_set_id = ?", req.ExpansionSetID, req.ExpansionSetID)
		}
		return query
	}
	var reasons []struct {
		Reason string
		Count  int
	}
	if err := scope().Select(holdReason + " AS reason, count(*) AS count").Where(pending).Group(holdReason).Order("reason").Scan(&reasons).Error; err != nil {
		return nil, meta, ungerr.Wrap(err, "counting card review reasons")
	}
	for _, reason := range reasons {
		meta.Reasons = append(meta.Reasons, reason.Reason)
		if req.Reason == "" || req.Reason == reason.Reason {
			meta.Pending += reason.Count
		}
	}
	var savedCount int64
	if err := scope().Where(saved).Count(&savedCount).Error; err != nil {
		return nil, meta, ungerr.Wrap(err, "counting saved card decisions")
	}
	meta.Saved = int(savedCount)
	query := scope()
	if req.View == "saved" {
		meta.Total = meta.Saved
		query = query.Where(saved)
	} else {
		meta.Total = meta.Pending
		query = query.Where(pending)
		if req.Reason != "" {
			query = query.Where(holdReason+" = ?", req.Reason)
		}
	}
	last := max(1, (meta.Total+req.Limit-1)/req.Limit)
	meta.Page = min(meta.Page, last)
	records := []entity.CardSourceRecord{}
	if err := query.Select("id", "expansion_set_id").Order("source, upstream_id, id").Limit(req.Limit).Offset((meta.Page - 1) * req.Limit).Find(&records).Error; err != nil {
		return nil, meta, ungerr.Wrap(err, "reading card review page")
	}
	return records, meta, nil
}

func (r *cardSourceRepository) ListNumberIdentities(ctx context.Context, setID uuid.UUID) ([]entity.CardSourceRecord, error) {
	if setID == uuid.Nil {
		return nil, ungerr.ValidationError("Source numbers require an Expansion Set")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var records []entity.CardSourceRecord
	if err := db.Select("id", "source", "upstream_id", "number", "reused_number", "card_id", "name", "image_url", "reference_url").Where("expansion_set_id = ?", setID).Order("source, upstream_id").Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading source number identities")
	}
	return records, nil
}

func (r *cardSourceRepository) ListForSelection(ctx context.Context, req dto.CardSourceListRequest) ([]entity.CardSourceRecord, error) {
	if req.ExpansionSetID == uuid.Nil && (req.Source == "" || len(req.UpstreamIDs) == 0) {
		return nil, ungerr.ValidationError("Source selection needs a set or source record IDs")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	query := db.Select("id", "source", "upstream_id", "expansion_set_id", "number", "reference_url", "name", "card_id", "accepted_number", "accepted_expansion_set_id", "reason", "decision", "decision_card_id", "comparison_failed", "image_url", "image_state", "validated_image_version", "hosted_image_version", "hosted_image_key", "jsonb_build_object('RarityID', observed_card->'RarityID') AS observed_card").Preload("Card", func(db *gorm.DB) *gorm.DB {
		return db.Select("id", "expansion_set_id", "image_key", "image_version")
	})
	if req.ExpansionSetID != uuid.Nil {
		query = query.Where("expansion_set_id = ? OR accepted_expansion_set_id = ?", req.ExpansionSetID, req.ExpansionSetID)
	}
	if req.Source != "" && len(req.UpstreamIDs) > 0 {
		query = query.Or("source = ? AND upstream_id IN ?", req.Source, req.UpstreamIDs)
	}
	var records []entity.CardSourceRecord
	if err := query.Order("source, upstream_id").Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "selecting Card source work")
	}
	return records, nil
}

func (r *cardSourceRepository) ListForSet(ctx context.Context, setID uuid.UUID) ([]entity.CardSourceRecord, error) {
	if setID == uuid.Nil {
		return nil, ungerr.ValidationError("Source records require an Expansion Set")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var records []entity.CardSourceRecord
	if err := db.Preload("Card", func(db *gorm.DB) *gorm.DB {
		return db.Omit("Raw")
	}).Where("expansion_set_id = ? OR accepted_expansion_set_id = ?", setID, setID).Order("source, upstream_id").Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card source records")
	}
	return records, nil
}

// ListForComparison omits review payloads and loads only the selected Card image version.
func (r *cardSourceRepository) ListForComparison(ctx context.Context, setID uuid.UUID) ([]entity.CardSourceRecord, error) {
	if setID == uuid.Nil {
		return nil, ungerr.ValidationError("Source records require an Expansion Set")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var records []entity.CardSourceRecord
	if err := db.Omit("ObservedCard", "DecisionHistory", "Candidates").Preload("Card", func(db *gorm.DB) *gorm.DB {
		return db.Select("id", "image_version")
	}).Where("expansion_set_id = ? OR accepted_expansion_set_id = ?", setID, setID).Order("source, upstream_id").Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card comparison records")
	}
	return records, nil
}

// ListCollectorObservations leaves validation and hosting evidence out of the listing comparison.
func (r *cardSourceRepository) ListForCard(ctx context.Context, cardID uuid.UUID) ([]entity.CardSourceRecord, error) {
	if cardID == uuid.Nil {
		return nil, ungerr.ValidationError("Source records require a Card")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var records []entity.CardSourceRecord
	if err := db.Omit("ObservedCard").Preload("Card", func(db *gorm.DB) *gorm.DB {
		return db.Select("id", "expansion_set_id", "image_key", "image_version", "image_upload_pending", "updated_by")
	}).Where("card_id = ?", cardID).Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card image readiness")
	}
	return records, nil
}

func (r *cardSourceRepository) ListCollectorObservations(ctx context.Context, setID uuid.UUID) ([]entity.CardSourceRecord, error) {
	if setID == uuid.Nil {
		return nil, ungerr.ValidationError("Source observations require an Expansion Set")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var records []entity.CardSourceRecord
	if err := db.Select("upstream_id", "number", "reference_url", "card_id", "reason", "image_url", "accepted_expansion_set_id").Where("source = ? AND expansion_set_id = ?", entity.SourceTCGCollector, setID).Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Collector observations")
	}
	return records, nil
}
