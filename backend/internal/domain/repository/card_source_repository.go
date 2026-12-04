package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type CardSourceRepository interface {
	crud.Repository[entity.CardSourceRecord]
	ListForSet(context.Context, uuid.UUID) ([]entity.CardSourceRecord, error)
}

type cardSourceRepository struct {
	crud.Repository[entity.CardSourceRecord]
}

func NewCardSourceRepository(base crud.Repository[entity.CardSourceRecord]) CardSourceRepository {
	return &cardSourceRepository{base}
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
	if err := db.Where("expansion_set_id = ? OR accepted_expansion_set_id = ?", setID, setID).Order("source, upstream_id").Find(&records).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card source records")
	}
	return records, nil
}
