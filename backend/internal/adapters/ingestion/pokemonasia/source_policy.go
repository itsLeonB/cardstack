package pokemonasia

import (
	"context"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"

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

func (in *Ingester) saveCard(ctx context.Context, card entity.Card, observation dto.CardSourceObservation) (entity.Card, string, error) {
	observation.Source = entity.SourcePokemonAsia
	imageSource := ""
	if !in.discovering {
		imageSource = entity.SourcePokemonAsia
	}
	result, err := in.identity.Save(ctx, dto.IngestCardRequest{Card: card, Observation: observation, ImageSource: imageSource})
	return result.Card, result.State, err
}
