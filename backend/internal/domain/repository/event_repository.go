package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type EventRepository interface {
	crud.Repository[entity.Event]
	NextRoundNumber(context.Context, uuid.UUID) (int, error)
	GetOwnedEvent(context.Context, uuid.UUID, uuid.UUID, bool) (entity.Event, error)
	FindPage(context.Context, uuid.UUID, int, int) ([]entity.Event, int, error)
}
type eventRepository struct{ crud.Repository[entity.Event] }

func NewEventRepository(base crud.Repository[entity.Event]) EventRepository {
	return &eventRepository{Repository: base}
}

// The caller holds the Event lock until the new Round commits.
func (r *eventRepository) NextRoundNumber(ctx context.Context, eventID uuid.UUID) (int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return 0, err
	}
	var n int
	if err := db.Model(&entity.EventRound{}).Where("event_id = ?", eventID).Select("COALESCE(MAX(number), 0) + 1").Scan(&n).Error; err != nil {
		return 0, ungerr.Wrap(err, "finding next round number")
	}
	return n, nil
}
func (r *eventRepository) GetOwnedEvent(ctx context.Context, profileID, id uuid.UUID, lock bool) (entity.Event, error) {
	if profileID == uuid.Nil || id == uuid.Nil {
		return entity.Event{}, ungerr.NotFoundError("event not found")
	}
	spec := crud.Specification[entity.Event]{Model: entity.Event{BaseEntity: crud.BaseEntity{ID: id}, ProfileID: profileID}, ForUpdate: lock}
	if !lock {
		spec.PreloadRelations = []string{"Rounds"}
	}
	event, err := r.FindFirst(ctx, spec)
	if err != nil {
		return entity.Event{}, err
	}
	if event.IsZero() {
		return entity.Event{}, ungerr.NotFoundError("event not found")
	}
	return event, nil
}
func (r *eventRepository) FindPage(ctx context.Context, profileID uuid.UUID, page, limit int) ([]entity.Event, int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := db.Model(&entity.Event{}).Where("profile_id = ?", profileID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "counting events")
	}
	events := []entity.Event{}
	if !pastLastPage(total, page, limit) {
		if err := query.Order("date DESC, created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Preload("Rounds").Find(&events).Error; err != nil {
			return nil, 0, ungerr.Wrap(err, "listing events")
		}
	}
	return events, int(total), nil
}
