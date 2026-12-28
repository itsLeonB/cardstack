package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type PlayedMatchRepository interface {
	FindPage(context.Context, uuid.UUID, int, int) ([]entity.PlayedMatch, int, error)
	FindPokemonNames(context.Context, []string) ([]string, error)
	crud.Repository[entity.PlayedMatch]
	GetOwnedMatch(context.Context, uuid.UUID, uuid.UUID, bool) (entity.PlayedMatch, error)
}

type playedMatchRepository struct {
	crud.Repository[entity.PlayedMatch]
}

func NewPlayedMatchRepository(base crud.Repository[entity.PlayedMatch]) PlayedMatchRepository {
	return &playedMatchRepository{Repository: base}
}

func (r *playedMatchRepository) GetOwnedMatch(ctx context.Context, profileID, id uuid.UUID, lock bool) (entity.PlayedMatch, error) {
	if profileID == uuid.Nil || id == uuid.Nil {
		return entity.PlayedMatch{}, ungerr.NotFoundError("match not found")
	}
	m, err := r.FindFirst(ctx, crud.Specification[entity.PlayedMatch]{Model: entity.PlayedMatch{BaseEntity: crud.BaseEntity{ID: id}, ProfileID: profileID}, ForUpdate: lock})
	if err != nil {
		return entity.PlayedMatch{}, err
	}
	if m.IsZero() {
		return entity.PlayedMatch{}, ungerr.NotFoundError("match not found")
	}
	return m, nil
}

func (r *playedMatchRepository) FindPokemonNames(ctx context.Context, names []string) ([]string, error) {
	if len(names) == 0 {
		return []string{}, nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var found []string
	if err := deckPokemon(db).Where("cards.name IN ?", names).Distinct("cards.name").Pluck("cards.name", &found).Error; err != nil {
		return nil, ungerr.Wrap(err, "finding opponent Key Pokémon")
	}
	return found, nil
}

func (r *playedMatchRepository) FindPage(ctx context.Context, profileID uuid.UUID, page, limit int) ([]entity.PlayedMatch, int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	matches := []entity.PlayedMatch{}
	err = crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		tx, err := r.GetGormInstance(ctx)
		if err != nil {
			return err
		}
		if err := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ, READ ONLY").Error; err != nil {
			return ungerr.Wrap(err, "starting played match read snapshot")
		}
		query := tx.Model(&entity.PlayedMatch{}).Where("profile_id = ?", profileID)
		if err := query.Count(&total).Error; err != nil {
			return ungerr.Wrap(err, "counting played matches")
		}
		if pastLastPage(total, page, limit) {
			return nil
		}
		if err := query.Order("played_date DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Find(&matches).Error; err != nil {
			return ungerr.Wrap(err, "listing played matches")
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return matches, int(total), nil
}
