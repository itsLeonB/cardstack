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

type EventRepository interface {
	crud.Repository[entity.Event]
	NextRoundNumber(context.Context, uuid.UUID) (int, error)
	GetOwnedEvent(context.Context, uuid.UUID, uuid.UUID, bool) (entity.Event, error)
	GetOwnedRound(context.Context, dto.RoundLookup) (entity.EventRound, error)
	FindPage(context.Context, dto.EventListRequest) ([]entity.Event, int, error)
}
type eventRepository struct {
	crud.Repository[entity.Event]
	rounds crud.Repository[entity.EventRound]
}

func NewEventRepository(base crud.Repository[entity.Event], rounds crud.Repository[entity.EventRound]) EventRepository {
	return &eventRepository{Repository: base, rounds: rounds}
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

// GetOwnedRound locks the Event before its Round to serialize all Event writers.
func (r *eventRepository) GetOwnedRound(ctx context.Context, req dto.RoundLookup) (entity.EventRound, error) {
	event, err := r.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
	if err != nil {
		return entity.EventRound{}, err
	}
	if req.RoundID == uuid.Nil {
		return entity.EventRound{}, ungerr.NotFoundError("round not found")
	}
	round, err := r.rounds.FindFirst(ctx, crud.Specification[entity.EventRound]{Model: entity.EventRound{BaseEntity: crud.BaseEntity{ID: req.RoundID}, EventID: event.ID}, ForUpdate: true})
	if err != nil {
		return entity.EventRound{}, err
	}
	if round.IsZero() {
		return entity.EventRound{}, ungerr.NotFoundError("round not found")
	}
	return round, nil
}
func (r *eventRepository) FindPage(ctx context.Context, req dto.EventListRequest) ([]entity.Event, int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := db.Model(&entity.Event{}).Where("profile_id = ?", req.ProfileID)
	if req.DeckID != uuid.Nil {
		query = query.Where("deck_id = ?", req.DeckID)
	}
	rounds := func(q *gorm.DB) *gorm.DB {
		switch req.Status {
		case "in_progress":
			return q.Where("round_result = ?", "")
		case "finished":
			return q.Where("round_result <> ?", "")
		}
		return q
	}
	if req.DeckID != uuid.Nil || req.Status != "" {
		query = query.Where("EXISTS (?)", rounds(db.Model(&entity.EventRound{}).Select("1").Where("event_id = events.id")))
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "counting events")
	}
	events := []entity.Event{}
	if !pastLastPage(total, req.Page, req.Limit) {
		if err := query.Select(`events.*,
 (SELECT COUNT(*) FROM event_rounds WHERE event_id = events.id) AS round_count,
 (SELECT COALESCE(SUM(1 + jsonb_array_length(extra_games)), 0) FROM event_rounds WHERE event_id = events.id) AS played_game_count`).Order("date DESC, created_at DESC, id DESC").Offset((req.Page-1)*req.Limit).Limit(req.Limit).Preload("Rounds", rounds).Find(&events).Error; err != nil {
			return nil, 0, ungerr.Wrap(err, "listing events")
		}
	}
	return events, int(total), nil
}
