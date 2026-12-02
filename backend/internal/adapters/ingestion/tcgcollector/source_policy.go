package tcgcollector

import (
	"context"
	"fmt"
	"strings"

	"github.com/google/uuid"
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

type cardMatch struct {
	localID  string
	existing entity.Card
}

func collectorLocalID(set entity.ExpansionSet, cards []entity.Card, listing cardListing) (cardMatch, error) {
	number, numeric := cardNumber(listing.Number)
	text, textual := textCardID(listing.Number)
	if !numeric && !textual {
		return cardMatch{}, ungerr.ValidationError("Collector Card has no usable number")
	}
	if set.UpdatedBy != entity.SourceTCGCollector && isBasicEnergy(listing.Name) {
		return cardMatch{}, nil
	}
	var match cardMatch
	for _, card := range cards {
		if set.UpdatedBy != entity.SourceTCGCollector && listing.Name == victorySymbol && normalizeSetCode(card.LocalID) == normalizeSetCode(set.Code) {
			return cardMatch{}, nil
		}
		n, ok := numericID(card.LocalID)
		if (numeric && ok && n == number) || (textual && card.LocalID == text) {
			if !match.existing.IsZero() {
				return cardMatch{}, &identityConflict{}
			}
			match.existing = card
		}
		if textual && card.LocalID != text {
			head, _, slash := strings.Cut(text, "/")
			if slash && card.LocalID == head {
				return cardMatch{}, &identityConflict{}
			}
		}
	}
	if !match.existing.IsZero() {
		return match, nil
	}
	if textual {
		match.localID = text
	} else {
		match.localID = fmt.Sprintf("%0*d", numberWidth(cards), number)
	}
	return match, nil
}

func (in *Ingester) cardTarget(ctx context.Context, setID uuid.UUID, listing cardListing, lock bool) (cardMatch, error) {
	if setID == uuid.Nil {
		return cardMatch{}, ungerr.ValidationError("Collector Card requires a set")
	}
	set, err := in.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: setID}}, ForUpdate: lock})
	if err != nil {
		return cardMatch{}, err
	}
	if set.IsZero() {
		return cardMatch{}, nil
	}
	cards, err := in.cards.FindAll(ctx, crud.Specification[entity.Card]{Model: entity.Card{ExpansionSetID: setID}, ForUpdate: lock})
	if err != nil {
		return cardMatch{}, err
	}
	return collectorLocalID(set, cards, listing)
}

func (in *Ingester) saveCard(ctx context.Context, card entity.Card, listing cardListing) (entity.Card, string, error) {
	var saved entity.Card
	state := "skipped"
	err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		target, err := in.cardTarget(ctx, card.ExpansionSetID, listing, true)
		if err != nil {
			return err
		}
		if target.localID == "" {
			saved = target.existing
			// Source-image observations retain metadata ownership and prefer an existing Asia source.
			if !saved.IsZero() && listing.ImageURL != "" && (saved.UpdatedBy == entity.SourceTCGCollector || strings.HasPrefix(saved.SourceImageURL, "https://static.tcgcollector.com/")) {
				saved.SourceImageURL = listing.ImageURL
				saved, err = in.cards.Update(ctx, saved)
			}
			return err
		}
		card.LocalID = target.localID
		saved, err = in.cards.Insert(ctx, card)
		state = "success"
		return err
	})
	return saved, state, err
}
