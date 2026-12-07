package tcgcollector

import (
	"context"
	"fmt"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type identityConflict struct{}

func (*identityConflict) Error() string {
	return "Collector identity is ambiguous; check the set or Card number."
}

func (in *Ingester) saveSet(ctx context.Context, run setRun, listing SetListing) (entity.ExpansionSet, error) {
	var saved entity.ExpansionSet
	err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		game, err := in.games.FindFirst(ctx, crud.Specification[entity.Game]{Model: entity.Game{BaseEntity: crud.BaseEntity{ID: run.gameID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if game.IsZero() {
			return ungerr.NotFoundError("Collector requires the existing Pokémon Game")
		}
		sets, err := in.sets.FindAll(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{GameID: game.ID}, ForUpdate: true})
		if err != nil {
			return err
		}
		for _, set := range sets {
			if normalizeSetCode(set.Code) == normalizeSetCode(listing.Code) {
				if !saved.IsZero() {
					return &identityConflict{}
				}
				saved = set
			}
		}
		if saved.IsZero() {
			saved, err = in.insertSet(ctx, run, listing)
			return err
		}
		// A missing logo is the only permitted change to an existing set, regardless of Source.
		if saved.SourceLogoURL == "" && listing.LogoURL != "" {
			if err := in.sets.FillSourceLogoURL(ctx, saved.ID, listing.LogoURL); err != nil {
				return err
			}
			saved.SourceLogoURL = listing.LogoURL
		}
		return nil
	})
	return saved, err
}

func (in *Ingester) saveCard(ctx context.Context, card entity.Card, listing cardListing) (entity.Card, string, error) {
	if listing.ImageURL != "" {
		card.SourceImageURL = listing.ImageURL
	}
	imageSource := ""
	if !in.discovering {
		imageSource = entity.SourceTCGCollector
	}
	result, err := in.identity.Save(ctx, dto.IngestCardRequest{Card: card, ImageSource: imageSource, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: listing.TCGCollectorID, Number: listing.Number, ReferenceURL: listing.PageURL, ReusedNumber: listing.ReusedNumber}})
	return result.Card, result.State, err
}

// observeCardImages never inserts a Card if its earlier match has disappeared.
func (in *Ingester) observeCardImages(ctx context.Context, set entity.ExpansionSet, listings []cardListing) error {
	if len(listings) == 0 {
		return nil
	}
	req := dto.ObserveCollectorRequest{ExpansionSetID: set.ID}
	imageSource := ""
	if !in.discovering {
		imageSource = entity.SourceTCGCollector
	}
	for _, listing := range listings {
		localID := listing.Number
		if n, ok := cardNumber(listing.Number); ok {
			localID = fmt.Sprintf("%03d", n)
		}
		req.Cards = append(req.Cards, dto.IngestCardRequest{ImageSource: imageSource, Card: entity.Card{LocalID: localID, Name: listing.Name, SourceImageURL: listing.ImageURL}, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: listing.TCGCollectorID, Number: listing.Number, ReferenceURL: listing.PageURL, ReusedNumber: listing.ReusedNumber}})
	}
	return in.identity.ObserveCollector(ctx, req)
}
