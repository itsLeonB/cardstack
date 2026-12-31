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
	WithReadSnapshot(context.Context, func(context.Context) error) error
	crud.Repository[entity.Deck]
	GetOwnedDeck(context.Context, uuid.UUID, uuid.UUID, bool) (entity.Deck, error)
	HasPlayHistory(context.Context, uuid.UUID) (bool, error)
	FindPokemon(context.Context, []uuid.UUID) ([]entity.Card, error)
	FindPage(context.Context, uuid.UUID, int, int, bool) ([]entity.Deck, int, error)
	ReplaceKeyPokemon(context.Context, uuid.UUID, []entity.DeckKeyPokemon) error
	FindRepresentatives(context.Context, []uuid.UUID) ([]entity.Card, error)
	SearchPokemon(context.Context, string, int, int) ([]entity.Card, int, error)
}

type deckRepository struct{ crud.Repository[entity.Deck] }

func NewDeckRepository(base crud.Repository[entity.Deck]) DeckRepository {
	return &deckRepository{Repository: base}
}

func (r *deckRepository) WithReadSnapshot(ctx context.Context, read func(context.Context) error) error {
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
			return ungerr.Wrap(err, "starting deck read snapshot")
		}
		return read(ctx)
	})
}

func (r *deckRepository) GetOwnedDeck(ctx context.Context, profileID, id uuid.UUID, lock bool) (entity.Deck, error) {
	if profileID == uuid.Nil || id == uuid.Nil {
		return entity.Deck{}, ungerr.NotFoundError("deck not found")
	}
	spec := crud.Specification[entity.Deck]{Model: entity.Deck{BaseEntity: crud.BaseEntity{ID: id}, ProfileID: profileID}, ForUpdate: lock}
	if !lock {
		spec.PreloadRelations = []string{"KeyPokemon"}
	}
	deck, err := r.FindFirst(ctx, spec)
	if err != nil {
		return entity.Deck{}, err
	}
	if deck.IsZero() {
		return entity.Deck{}, ungerr.NotFoundError("deck not found")
	}
	return deck, nil
}

func (r *deckRepository) HasPlayHistory(ctx context.Context, id uuid.UUID) (bool, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return false, err
	}
	var used bool
	if err := db.Raw("SELECT EXISTS (SELECT 1 FROM events WHERE deck_id = ? UNION ALL SELECT 1 FROM played_matches WHERE deck_id = ?)", id, id).Scan(&used).Error; err != nil {
		return false, ungerr.Wrap(err, "checking Deck play history")
	}
	return used, nil
}

func (r *deckRepository) ReplaceKeyPokemon(ctx context.Context, deckID uuid.UUID, keys []entity.DeckKeyPokemon) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	if err := db.Where("deck_id = ?", deckID).Delete(&entity.DeckKeyPokemon{}).Error; err != nil {
		return ungerr.Wrap(err, "removing deck key Pokémon")
	}
	if err := db.CreateInBatches(&keys, 1000).Error; err != nil {
		return ungerr.Wrap(err, "saving deck key Pokémon")
	}
	return nil
}

func pastLastPage(total int64, page, limit int) bool {
	return page < 1 || limit < 1 || total == 0 || int64(page-1) > (total-1)/int64(limit)
}

func (r *deckRepository) FindPage(ctx context.Context, profileID uuid.UUID, page, limit int, includeArchived bool) ([]entity.Deck, int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, 0, err
	}
	query := db.Model(&entity.Deck{}).Where("profile_id = ?", profileID)
	if !includeArchived {
		query = query.Where("archived = false")
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "counting decks")
	}
	if pastLastPage(total, page, limit) {
		return []entity.Deck{}, int(total), nil
	}
	var decks []entity.Deck
	if err := query.Order("created_at DESC, id DESC").Offset((page - 1) * limit).Limit(limit).Preload("KeyPokemon").Find(&decks).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "listing decks")
	}
	return decks, int(total), nil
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

func (r *deckRepository) FindRepresentatives(ctx context.Context, deckIDs []uuid.UUID) ([]entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	names := db.Model(&entity.DeckKeyPokemon{}).Select("name").Where("deck_id IN ?", deckIDs)
	ids := deckPokemon(db).Select("DISTINCT ON (cards.name COLLATE \"C\") cards.id").Where("cards.name IN (?)", names).Order("cards.name COLLATE \"C\", cards.id")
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
	if pastLastPage(total, page, limit) {
		return []entity.Card{}, int(total), nil
	}
	ids := query.Select("DISTINCT ON (cards.name COLLATE \"C\") cards.id").Order("cards.name COLLATE \"C\", cards.id").Offset((page - 1) * limit).Limit(limit)
	var cards []entity.Card
	if err := db.Model(&entity.Card{}).Where("id IN (?)", ids).Order("name COLLATE \"C\", id").Preload("Rarity").Preload("ExpansionSet").Find(&cards).Error; err != nil {
		return nil, 0, ungerr.Wrap(err, "searching key Pokémon")
	}
	return cards, int(total), nil
}
