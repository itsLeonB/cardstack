package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm"
)

type DeckRepository interface {
	crud.Repository[entity.Deck]
	GetOwnedDeck(context.Context, uuid.UUID, uuid.UUID, bool) (entity.Deck, error)
	FindPokemon(context.Context, []uuid.UUID) ([]entity.Card, error)
	FindRepresentatives(context.Context, []string) ([]entity.Card, error)
	SearchPokemon(context.Context, string, int, int) ([]entity.Card, int, error)
}

type deckRepository struct{ crud.Repository[entity.Deck] }

func NewDeckRepository(base crud.Repository[entity.Deck]) DeckRepository {
	return &deckRepository{Repository: base}
}

func (r *deckRepository) GetOwnedDeck(ctx context.Context, profileID, id uuid.UUID, lock bool) (entity.Deck, error) {
	if profileID == uuid.Nil || id == uuid.Nil {
		return entity.Deck{}, ungerr.NotFoundError("deck not found")
	}
	deck, err := r.FindFirst(ctx, crud.Specification[entity.Deck]{Model: entity.Deck{BaseEntity: crud.BaseEntity{ID: id}, ProfileID: profileID}, ForUpdate: lock})
	if err != nil {
		return entity.Deck{}, err
	}
	if deck.IsZero() {
		return entity.Deck{}, ungerr.NotFoundError("deck not found")
	}
	return deck, nil
}

func deckPokemon(db *gorm.DB) *gorm.DB {
	return visibleCards(db.Model(&entity.Card{}), false).
		Where("cards.category = ?", "Pokémon").
		Where("cards.expansion_set_id IN (SELECT expansion_sets.id FROM expansion_sets JOIN games ON games.id = expansion_sets.game_id WHERE games.slug = ?)", "pokemon-tcg")
}

func (r *deckRepository) FindPokemon(ctx context.Context, ids []uuid.UUID) ([]entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var cards []entity.Card
	if err := deckPokemon(db).Where("cards.id IN ?", ids).Find(&cards).Error; err != nil {
		return nil, ungerr.Wrap(err, "finding deck Pokémon")
	}
	return cards, nil
}

func (r *deckRepository) FindRepresentatives(ctx context.Context, names []string) ([]entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	ids := deckPokemon(db).Select("DISTINCT ON (cards.name COLLATE \"C\") cards.id").Where("cards.name IN ?", names).Order("cards.name COLLATE \"C\", cards.id")
	var cards []entity.Card
	if err := db.Model(&entity.Card{}).Where("id IN (?)", ids).Preload("Rarity").Preload("ExpansionSet").Find(&cards).Error; err != nil {
		return nil, ungerr.Wrap(err, "finding deck representatives")
	}
	return cards, nil
}

func (r *deckRepository) SearchPokemon(ctx context.Context, search string, page, limit int) ([]entity.Card, int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := deckPokemon(db).Where("cards.name ILIKE ?", "%"+search+"%")
	var total int64
	if err := db.Table("(?) AS names", query.Session(&gorm.Session{}).Select(`cards.name COLLATE "C"`).Group(`cards.name COLLATE "C"`)).Count(&total).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "counting key Pokémon")
	}
	ids := query.Select("DISTINCT ON (cards.name COLLATE \"C\") cards.id").Order("cards.name COLLATE \"C\", cards.id").Offset((page - 1) * limit).Limit(limit)
	var cards []entity.Card
	if err := db.Model(&entity.Card{}).Where("id IN (?)", ids).Order("name COLLATE \"C\", id").Preload("Rarity").Preload("ExpansionSet").Find(&cards).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "searching key Pokémon")
	}
	return cards, int(total), nil
}
