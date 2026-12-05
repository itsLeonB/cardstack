package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm"
)

// MatchRepository is the persistence access the scan match endpoint needs.
type MatchRepository interface {
	// CardsByIDs returns the Cards with the given ids, in no particular order,
	// with the joins a CardSummary needs. An unknown id is simply absent.
	CardsByIDs(ctx context.Context, ids []uuid.UUID) ([]CardResult, error)
	// ReprintsOf returns the Cards of the Reprint rule for source, leaving out
	// exclude: same normalized name, an embedding of model within maxDistance
	// of source's, in a published Expansion Set inside filter. Each Card is
	// returned once, with the nearest distance of its embeddings, ordered by
	// distance, then newest Expansion Set first. A source without an embedding
	// returns nothing.
	ReprintsOf(ctx context.Context, model string, source uuid.UUID, exclude []uuid.UUID, maxDistance float64, filter ScanFilter) ([]CardDistance, error)
	// HasCatalogArt reports whether card has a catalog embedding of model, the
	// only art ReprintsOf compares (docs/adr/0027).
	HasCatalogArt(ctx context.Context, model string, card uuid.UUID) (bool, error)
}

// ScanFilter narrows a scan search to Expansion Sets and Rarities. An empty
// slice means no restriction on that field; unpublished sets stay excluded.
type ScanFilter struct {
	ExpansionSetIDs []uuid.UUID
	RarityIDs       []uuid.UUID
}

// scopeScanFilter narrows a cards query to filter. Call it before any limit,
// so filtered-out rows never take a candidate slot.
func scopeScanFilter(query *gorm.DB, filter ScanFilter) *gorm.DB {
	if len(filter.ExpansionSetIDs) > 0 {
		query = query.Where("cards.expansion_set_id IN ?", filter.ExpansionSetIDs)
	}
	if len(filter.RarityIDs) > 0 {
		query = query.Where("cards.rarity_id IN ?", filter.RarityIDs)
	}
	return query
}

// matchRepository embeds a crud.Repository only for GetGormInstance.
type matchRepository struct {
	crud.Repository[entity.Card]
}

// NewMatchRepository builds a MatchRepository over base's database.
func NewMatchRepository(base crud.Repository[entity.Card]) MatchRepository {
	return &matchRepository{Repository: base}
}

func (r *matchRepository) CardsByIDs(ctx context.Context, ids []uuid.UUID) ([]CardResult, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	var results []CardResult
	err = withCardResultJoins(db.Table("cards")).
		Select(cardResultColumns).
		Where("cards.id IN ?", ids).
		Find(&results).
		Error
	if err != nil {
		return nil, ungerr.Wrap(err, "loading matched cards")
	}
	return results, nil
}

func (r *matchRepository) ReprintsOf(ctx context.Context, model string, source uuid.UUID, exclude []uuid.UUID, maxDistance float64, filter ScanFilter) ([]CardDistance, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}

	// The art test compares every pair of the two Cards' catalog embeddings for
	// model and keeps the nearest, so a Card with several rows is judged by its
	// nearest one. User-source rows (ADR-0027) are not catalog art, so they never
	// count here.
	var reprints []CardDistance
	query := db.Table("cards").
		Select("cards.id AS card_id, MIN(ce.embedding <=> se.embedding) AS distance").
		Joins("JOIN expansion_sets ON expansion_sets.id = cards.expansion_set_id AND expansion_sets.published = true").
		Joins("JOIN card_embeddings ce ON ce.card_id = cards.id AND ce.model = ? AND ce.source = 'catalog'", model).
		Joins("JOIN cards src ON src.id = COALESCE((SELECT card_id FROM card_id_aliases WHERE retired_id = ?), ?::uuid)", source, source).
		Joins("JOIN expansion_sets src_set ON src_set.id = src.expansion_set_id AND src_set.published = true").
		Joins("JOIN card_embeddings se ON se.card_id = src.id AND se.model = ? AND se.source = 'catalog'", model).
		Where(currentCatalogImage("cards", "ce")).
		Where(currentCatalogImage("src", "se")).
		Where(normalizedName("cards.name")+" = "+normalizedName("src.name")).
		Where("cards.id NOT IN ? AND cards.id NOT IN (SELECT card_id FROM card_id_aliases WHERE retired_id IN ?)", exclude, exclude)
	err = scopeScanFilter(query, filter).
		Group("cards.id, expansion_sets.release_date").
		Having("MIN(ce.embedding <=> se.embedding) <= ?", maxDistance).
		Order("distance, expansion_sets.release_date DESC NULLS LAST, cards.id").
		Scan(&reprints).
		Error
	if err != nil {
		return nil, ungerr.Wrap(err, "searching reprints")
	}
	return reprints, nil
}

func (r *matchRepository) HasCatalogArt(ctx context.Context, model string, card uuid.UUID) (bool, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return false, err
	}

	var found bool
	err = db.Raw("SELECT EXISTS (SELECT 1 FROM card_embeddings ce JOIN cards ON cards.id = ce.card_id WHERE ce.card_id = ? AND ce.model = ? AND ce.source = 'catalog' AND "+currentCatalogImage("cards", "ce")+")", card, model).
		Scan(&found).
		Error
	if err != nil {
		return false, ungerr.Wrap(err, "checking catalog art")
	}
	return found, nil
}

// normalizedName is the Card name the Reprint rule compares: case and runs of
// whitespace folded. It must match idx_cards_normalized_name, or the lookup
// scans the table.
func normalizedName(column string) string {
	return "btrim(regexp_replace(lower(" + column + "), '\\s+', ' ', 'g'))"
}
