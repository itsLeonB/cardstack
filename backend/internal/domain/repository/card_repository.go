package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm/clause"
)

// CardRepository is crud.Repository[entity.Card] plus the per-set aggregate
// go-crud has no equivalent for.
type CardRepository interface {
	crud.Repository[entity.Card]
	// ListIdentitiesInSet returns lightweight identity and revision evidence; fetch the matched Card before updating it.
	ListIdentitiesInSet(ctx context.Context, setID uuid.UUID, lock bool) ([]entity.Card, error)
	// ListImageStatesInSet locks identity and image-source fields, without source pages.
	ListImageStatesInSet(ctx context.Context, setID uuid.UUID) ([]entity.Card, error)
	ListImageIDs(context.Context) ([]entity.Card, error)
	// FindForDisplay omits Raw; use FindFirst for read-modify-write operations.
	FindForDisplay(ctx context.Context, setID uuid.UUID, localID string) (entity.Card, error)
	// CountsByExpansionSet returns the Card count and the count without a
	// hosted image for each Expansion Set of the Game that has Cards. A set
	// with no Cards is absent from the map.
	CountsByExpansionSet(ctx context.Context, gameID uuid.UUID) (map[uuid.UUID]CardCounts, error)
	// Exists reports whether a Card with the ID exists and is visible to a
	// user, so a Card of an unpublished set counts as absent. It counts rows
	// instead of loading one, so the Card's raw HTML is never read.
	Exists(ctx context.Context, id uuid.UUID) (bool, error)
	// ResolveID leaves live and unknown IDs unchanged; callers must still check access.
	ResolveID(ctx context.Context, id uuid.UUID) (uuid.UUID, error)
}

// CardCounts is one Expansion Set's Card totals.
type CardCounts struct {
	Total        int
	WithoutImage int
}

type cardRepository struct {
	crud.Repository[entity.Card]
}

func NewCardRepository(base crud.Repository[entity.Card]) CardRepository {
	return &cardRepository{Repository: base}
}

func (r *cardRepository) ResolveID(ctx context.Context, id uuid.UUID) (uuid.UUID, error) {
	if id == uuid.Nil {
		return id, nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	var row struct{ ID uuid.UUID }
	if err := db.Raw("SELECT COALESCE((SELECT card_id FROM card_id_aliases WHERE retired_id = ?), ?::uuid) AS id", id, id).Scan(&row).Error; err != nil {
		return uuid.Nil, ungerr.Wrap(err, "resolving Card identity")
	}
	return row.ID, nil
}

func (r *cardRepository) ListIdentitiesInSet(ctx context.Context, setID uuid.UUID, lock bool) ([]entity.Card, error) {
	if setID == uuid.Nil {
		return nil, ungerr.ValidationError("Card identities require an Expansion Set")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	query := db.Select("id", "expansion_set_id", "local_id", "name", "created_by", "source_image_url", "image_version", "image_key").Where("expansion_set_id = ?", setID)
	if lock {
		query = query.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var cards []entity.Card
	if err := query.Find(&cards).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card identities")
	}
	return cards, nil
}

// ListImageIDs leaves full source pages out of catalog image selection.
func (r *cardRepository) ListImageIDs(ctx context.Context) ([]entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var cards []entity.Card
	if err := db.Select("id").Order("id").Find(&cards).Error; err != nil {
		return nil, ungerr.Wrap(err, "listing Card image work")
	}
	return cards, nil
}

func (r *cardRepository) ListImageStatesInSet(ctx context.Context, setID uuid.UUID) ([]entity.Card, error) {
	if setID == uuid.Nil {
		return nil, ungerr.ValidationError("Card image states require an Expansion Set")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var cards []entity.Card
	if err := db.Select("id", "local_id", "source_image_url", "updated_by").Where("expansion_set_id = ?", setID).Clauses(clause.Locking{Strength: "UPDATE"}).Find(&cards).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading Card image states")
	}
	return cards, nil
}

func (r *cardRepository) FindForDisplay(ctx context.Context, setID uuid.UUID, localID string) (entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return entity.Card{}, err
	}
	var cards []entity.Card
	if err := db.Omit("Raw").Where("expansion_set_id = ? AND local_id = ?", setID, localID).Limit(2).Find(&cards).Error; err != nil {
		return entity.Card{}, ungerr.Wrap(err, "reading Card for display")
	}
	if len(cards) > 1 {
		return entity.Card{}, ungerr.ConflictError("Several printed designs share this number; use the Card ID")
	}
	if len(cards) == 0 {
		return entity.Card{}, nil
	}
	return cards[0], nil
}

func (r *cardRepository) CountsByExpansionSet(ctx context.Context, gameID uuid.UUID) (map[uuid.UUID]CardCounts, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	var rows []struct {
		ExpansionSetID uuid.UUID
		Total          int
		WithoutImage   int
	}
	// The join scopes the Cards to the Game in the query itself.
	err = db.Table("cards AS c").
		Select("c.expansion_set_id, COUNT(*) AS total, COUNT(*) FILTER (WHERE c.image_key = '') AS without_image").
		Joins("JOIN expansion_sets AS es ON es.id = c.expansion_set_id").
		Where("es.game_id = ?", gameID).
		Group("c.expansion_set_id").
		Scan(&rows).
		Error
	if err != nil {
		return nil, ungerr.Wrap(err, "counting cards by expansion set")
	}

	counts := make(map[uuid.UUID]CardCounts, len(rows))
	for _, row := range rows {
		counts[row.ExpansionSetID] = CardCounts{Total: row.Total, WithoutImage: row.WithoutImage}
	}

	return counts, nil
}

func (r *cardRepository) Exists(ctx context.Context, id uuid.UUID) (bool, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return false, err
	}

	var count int64
	err = visibleCards(db.Model(&entity.Card{}).Where("id = ?", id), false).Count(&count).Error
	if err != nil {
		return false, ungerr.Wrap(err, "counting cards")
	}

	return count > 0, nil
}
