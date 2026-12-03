package pokemonasia

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/catalogidentity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type identityConflict struct{}

func (*identityConflict) Error() string {
	return "Asia identity conflicts with existing catalog keys; check the set alias or Card number before retrying."
}

func (in *Ingester) saveExpansionSet(ctx context.Context, gameID, localeID, seriesID uuid.UUID, listing expansionListing) (entity.ExpansionSet, string, error) {
	var saved entity.ExpansionSet
	state := "success"
	if gameID == uuid.Nil || listing.Code == "" {
		return saved, state, ungerr.ValidationError("Asia set needs a Game and code")
	}
	err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		game, err := in.games.FindFirst(ctx, crud.Specification[entity.Game]{Model: entity.Game{BaseEntity: crud.BaseEntity{ID: gameID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if game.IsZero() {
			return ungerr.NotFoundError("Asia Game not found")
		}
		sets, err := in.sets.FindAll(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{GameID: gameID}, ForUpdate: true})
		if err != nil {
			return err
		}
		code := catalogidentity.SetCode(listing.Code)
		for _, set := range sets {
			if catalogidentity.SetCode(set.Code) == code {
				if !saved.IsZero() {
					return &identityConflict{}
				}
				saved = set
			}
		}
		releaseDate := listing.ReleaseDate
		if saved.IsZero() {
			saved, err = in.sets.Insert(ctx, entity.ExpansionSet{GameID: gameID, Code: code, Name: listing.Name, LocaleID: localeID, SeriesID: &seriesID, ReleaseDate: &releaseDate, SourceImageURL: listing.ImageURL, CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia})
			return err
		}
		// Source-image observations do not transfer metadata ownership or replace hosted assets.
		saved.SourceImageURL = listing.ImageURL
		if saved.UpdatedBy == entity.SourceTCGCollector {
			saved.Name = listing.Name
			saved.ReleaseDate = &releaseDate
			saved.UpdatedBy = entity.SourcePokemonAsia
		} else {
			state = "skipped"
		}
		saved, err = in.sets.Update(ctx, saved)
		return err
	})
	return saved, state, err
}

func (in *Ingester) saveCard(ctx context.Context, card entity.Card) (entity.Card, string, error) {
	var saved entity.Card
	state := "success"
	if card.ExpansionSetID == uuid.Nil || card.LocalID == "" {
		return saved, state, ungerr.ValidationError("Asia Card needs a set and number")
	}
	err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		set, err := in.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: card.ExpansionSetID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if set.IsZero() {
			return ungerr.NotFoundError("Asia set not found")
		}
		cards, err := in.cards.ListIdentitiesInSet(ctx, card.ExpansionSetID, true)
		if err != nil {
			return err
		}
		number, numeric := catalogidentity.NumericCardID(card.LocalID)
		for _, existing := range cards {
			candidate, ok := catalogidentity.NumericCardID(existing.LocalID)
			matches := existing.LocalID == card.LocalID || (numeric && ok && candidate == number)
			if matches {
				if !saved.IsZero() {
					return &identityConflict{}
				}
				saved = existing
				continue
			}
			head, _, slash := strings.Cut(existing.LocalID, "/")
			if slash && head == card.LocalID {
				return &identityConflict{}
			}
			// Asia type/set codes cannot identify the Collector's numbered special Cards.
			if !numeric && ok && existing.CreatedBy == entity.SourceTCGCollector && (card.Category == categoryEnergi || catalogidentity.SetCode(card.LocalID) == catalogidentity.SetCode(set.Code)) {
				return &identityConflict{}
			}
		}
		if saved.IsZero() {
			saved, err = in.cards.Insert(ctx, card)
			return err
		}
		saved, err = in.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: saved.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		saved.SourceImageURL = card.SourceImageURL
		if saved.UpdatedBy == entity.SourceTCGCollector {
			saved.Name = card.Name
			saved.Category = card.Category
			saved.Illustrator = card.Illustrator
			saved.Tags = card.Tags
			saved.RarityID = card.RarityID
			saved.Attributes = card.Attributes
			saved.Raw = card.Raw
			saved.UpdatedBy = entity.SourcePokemonAsia
		} else {
			state = "skipped"
		}
		saved, err = in.cards.Update(ctx, saved)
		return err
	})
	return saved, state, err
}
