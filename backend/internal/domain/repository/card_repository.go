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
	CardsByIDs(ctx context.Context, ids []uuid.UUID) ([]entity.Card, error)
	// ListIdentitiesInSet returns lightweight identity and revision evidence; fetch the matched Card before updating it.
	ListIdentitiesInSet(ctx context.Context, setID uuid.UUID, lock bool) ([]entity.Card, error)
	// ListImageStatesInSet locks identity and image-source fields, without source pages.
	ListImageStatesInSet(ctx context.Context, setID uuid.UUID) ([]entity.Card, error)
	ListImageIDs(context.Context) ([]entity.Card, error)
	CountWithoutHostedImage(context.Context) (int, error)
	ImageReportCounts(context.Context) (CardImageReportCounts, error)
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
}

type CardImageReportCounts struct {
	Covered, Uncovered                       int64
	Valid, Missing, Invalid, Unknown, Hosted int64
	Fallback                                 int64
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

func (r *cardRepository) CardsByIDs(ctx context.Context, ids []uuid.UUID) ([]entity.Card, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	cards := []entity.Card{}
	for start := 0; start < len(ids); start += 200 {
		var batch []entity.Card
		if err := db.Where("id IN ?", ids[start:min(start+200, len(ids))]).Find(&batch).Error; err != nil {
			return nil, ungerr.Wrap(err, "reading source review Cards")
		}
		cards = append(cards, batch...)
	}
	return cards, nil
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

func (r *cardRepository) CountWithoutHostedImage(ctx context.Context) (int, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	if err := db.Model(&entity.Card{}).Where("image_key = '' OR (image_upload_pending AND image_key = 'cards/' || id::text)").Count(&count).Error; err != nil {
		return 0, ungerr.Wrap(err, "counting Cards without a usable hosted image")
	}
	return int(count), nil
}

func (r *cardRepository) ImageReportCounts(ctx context.Context) (CardImageReportCounts, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return CardImageReportCounts{}, err
	}
	var counts CardImageReportCounts
	err = db.Raw(`
SELECT coverage.*, sources.*
FROM (
	SELECT COUNT(*) FILTER (WHERE image_key <> '' AND (NOT image_upload_pending OR image_key <> 'cards/' || id::text)) AS covered,
		COUNT(*) FILTER (WHERE image_key = '' OR (image_upload_pending AND image_key = 'cards/' || id::text)) AS uncovered
	FROM cards
) AS coverage
CROSS JOIN (
	SELECT COUNT(*) FILTER (WHERE s.image_state IN ('hosted', 'validated')) AS valid,
		COUNT(*) FILTER (WHERE s.image_state = 'missing') AS missing,
		COUNT(*) FILTER (WHERE s.image_state = 'invalid') AS invalid,
		COUNT(*) - COUNT(*) FILTER (WHERE s.image_state IN ('hosted', 'validated', 'missing', 'invalid')) AS unknown,
		COUNT(*) FILTER (WHERE s.image_state = 'hosted' AND s.hosted_image_key <> '' AND s.hosted_image_version <> '' AND s.hosted_image_version = s.validated_image_version) AS hosted,
		COUNT(DISTINCT c.id) FILTER (WHERE s.source = ? AND (NOT c.image_upload_pending OR c.image_key <> 'cards/' || c.id::text)
			AND s.hosted_image_key <> '' AND c.image_key = s.hosted_image_key AND c.image_version = s.hosted_image_version) AS fallback
	FROM card_source_records AS s
	LEFT JOIN cards AS c ON c.id = s.card_id
) AS sources`, entity.SourceTCGCollector).Scan(&counts).Error
	if err != nil {
		return CardImageReportCounts{}, ungerr.Wrap(err, "counting catalog image coverage")
	}
	return counts, nil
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
