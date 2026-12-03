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
	cards, err := in.cards.ListIdentitiesInSet(ctx, setID, lock)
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
			if !target.existing.IsZero() {
				target.existing, err = in.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: target.existing.ID}}, ForUpdate: true})
				if err != nil {
					return err
				}
			}
			saved, err = in.observeCardImage(ctx, target.existing, listing)
			return err
		}
		card.LocalID = target.localID
		saved, err = in.cards.Insert(ctx, card)
		state = "success"
		return err
	})
	return saved, state, err
}

// observeCardImages never inserts a Card if its earlier match has disappeared.
func (in *Ingester) observeCardImages(ctx context.Context, set entity.ExpansionSet, listings []cardListing) error {
	if len(listings) == 0 {
		return nil
	}
	cards, err := in.cards.ListImageStatesInSet(ctx, set.ID)
	if err != nil {
		return err
	}
	for _, listing := range listings {
		target, err := collectorLocalID(set, cards, listing)
		if err != nil {
			return err
		}
		if !imageObservationChanges(target.existing, listing) {
			continue
		}
		card, err := in.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: target.existing.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if _, err := in.observeCardImage(ctx, card, listing); err != nil {
			return err
		}
	}
	return nil
}

// The caller holds the Card lock; observations do not transfer metadata ownership or replace hosted images.
func (in *Ingester) observeCardImage(ctx context.Context, card entity.Card, listing cardListing) (entity.Card, error) {
	if !imageObservationChanges(card, listing) {
		return card, nil
	}
	card.SourceImageURL = listing.ImageURL
	return in.cards.Update(ctx, card)
}

func imageObservationChanges(card entity.Card, listing cardListing) bool {
	return !card.IsZero() && listing.ImageURL != "" && listing.ImageURL != card.SourceImageURL &&
		(card.UpdatedBy == entity.SourceTCGCollector || strings.HasPrefix(card.SourceImageURL, "https://static.tcgcollector.com/"))
}
