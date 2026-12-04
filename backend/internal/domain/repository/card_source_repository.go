package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm"
)

type CardSourceRepository interface {
	ListNumberIdentities(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	crud.Repository[entity.CardSourceRecord]
	ListForSet(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	ListForCard(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
	ListCollectorObservations(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
}

type cardSourceRepository struct {
	crud.Repository[entity.CardSourceRecord]
}

func NewCardSourceRepository(base crud.Repository[entity.CardSourceRecord]) CardSourceRepository {
	return &cardSourceRepository{base}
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
	if err := db.Select("id", "source", "upstream_id", "number", "reused_number", "card_id", "name", "image_url", "reference_url").Where("expansion_set_id = ?", setID).Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading source number identities")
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
	if err := db.Omit("ObservedCard").Preload("Card", func(db *gorm.DB) *gorm.DB {
		return db.Select("id", "expansion_set_id", "image_key", "image_version", "image_upload_pending", "updated_by")
	}).Where("expansion_set_id = ? OR accepted_expansion_set_id = ?", setID, setID).Order("source, upstream_id").Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card source records")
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
