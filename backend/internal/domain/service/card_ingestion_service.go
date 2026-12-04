package service

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/catalogidentity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type CardIngestionService interface {
	Save(context.Context, dto.IngestCardRequest) (dto.IngestCardResult, error)
	ObserveCollector(context.Context, dto.ObserveCollectorRequest) error
	ListSources(context.Context, dto.CardSourceListRequest) ([]dto.CardSourceRecord, error)
}

type cardIngestionService struct {
	transactor crud.Transactor
	sets       crud.Repository[entity.ExpansionSet]
	cards      repository.CardRepository
	sources    repository.CardSourceRepository
}

func NewCardIngestionService(transactor crud.Transactor, sets crud.Repository[entity.ExpansionSet], cards repository.CardRepository, sources repository.CardSourceRepository) CardIngestionService {
	return &cardIngestionService{transactor: transactor, sets: sets, cards: cards, sources: sources}
}

func (s *cardIngestionService) Save(ctx context.Context, req dto.IngestCardRequest) (dto.IngestCardResult, error) {
	result := dto.IngestCardResult{State: "held"}
	card, observation := req.Card, req.Observation
	if card.ExpansionSetID == uuid.Nil || card.LocalID == "" || observation.UpstreamID == "" || observation.Number == "" || (observation.Source != entity.SourcePokemonAsia && observation.Source != entity.SourceTCGCollector) {
		return result, ungerr.ValidationError("Card ingestion needs a set, number and source record ID")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: card.ExpansionSetID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if set.IsZero() {
			return ungerr.NotFoundError("Card ingestion set not found")
		}
		record, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{Source: observation.Source, UpstreamID: observation.UpstreamID}, ForUpdate: true})
		if err != nil {
			return err
		}
		fresh := record.IsZero()
		if fresh {
			record.Source, record.UpstreamID = observation.Source, observation.UpstreamID
		}
		record.ExpansionSetID, record.Number, record.ReferenceURL = set.ID, observation.Number, observation.ReferenceURL
		if record.ImageURL != card.SourceImageURL {
			record.ImageURL, record.ImageState = card.SourceImageURL, "unknown"
		}
		var target entity.Card
		reason := record.HoldReason()
		if reason == "metadata-unavailable" {
			reason = ""
		}
		if record.CardID != nil {
			if record.AcceptedExpansionSetID == nil || *record.AcceptedExpansionSetID != set.ID || !equivalentSourceNumber(record.AcceptedNumber, observation.Number) {
				reason = "source-identity-changed"
			}
			if reason == "" {
				target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: *record.CardID}}, ForUpdate: true})
				if err != nil {
					return err
				}
				if target.IsZero() || target.ExpansionSetID != set.ID {
					reason = "linked-card-moved"
				}
			}
		} else if reason == "" {
			cards, err := s.cards.ListIdentitiesInSet(ctx, set.ID, true)
			if err != nil {
				return err
			}
			target, reason = sourceCardTarget(set, cards, req)
			if !target.IsZero() && reason == "" {
				linked, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{Source: observation.Source, CardID: &target.ID}})
				if err != nil {
					return err
				}
				if !linked.IsZero() {
					reason = "number-reused-by-source"
				}
			}
		}
		if reason == "" && observation.ReusedNumber && record.CardID == nil {
			reason = "number-reused-by-source"
		}
		if reason == "" {
			if target.IsZero() {
				if card.RarityID == uuid.Nil {
					reason = "metadata-unavailable"
				} else {
					card.CreatedBy, card.UpdatedBy = observation.Source, observation.Source
					target, err = s.cards.Insert(ctx, card)
					if err != nil {
						return err
					}
					result.State = "success"
				}
			} else {
				if record.CardID == nil {
					target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: target.ID}}, ForUpdate: true})
					if err != nil {
						return err
					}
				}
				result.State = "skipped"
				if observation.Source == entity.SourcePokemonAsia {
					target.SourceImageURL = card.SourceImageURL
					if target.UpdatedBy == entity.SourceTCGCollector && card.RarityID != uuid.Nil {
						if !equivalentSourceNumber(target.LocalID, card.LocalID) {
							target.LocalID = card.LocalID
						}
						target.Name, target.Category = card.Name, card.Category
						target.Illustrator, target.Tags, target.RarityID = card.Illustrator, card.Tags, card.RarityID
						target.Attributes, target.Raw, target.UpdatedBy = card.Attributes, card.Raw, entity.SourcePokemonAsia
						result.State = "success"
					}
				} else if collectorImageObservationChanges(target, card.SourceImageURL) {
					target.SourceImageURL = card.SourceImageURL
				}
				target, err = s.cards.Update(ctx, target)
				if err != nil {
					return err
				}
			}
			if reason == "" {
				record.CardID, record.AcceptedExpansionSetID, record.AcceptedNumber = &target.ID, &set.ID, observation.Number
				result.Card = target
			}
		}
		record.Reason, result.Reason = reason, reason
		if reason != "" {
			result.State = "held"
		}
		if fresh {
			_, err = s.sources.Insert(ctx, record)
		} else {
			_, err = s.sources.Update(ctx, record)
		}
		return err
	})
	return result, err
}

func equivalentSourceNumber(a, b string) bool {
	return catalogidentity.CardNumberKey(a) == catalogidentity.CardNumberKey(b)
}

func collectorImageObservationChanges(card entity.Card, imageURL string) bool {
	return imageURL != "" && imageURL != card.SourceImageURL && (card.UpdatedBy == entity.SourceTCGCollector || strings.HasPrefix(card.SourceImageURL, "https://static.tcgcollector.com/"))
}

func sourceCardTarget(set entity.ExpansionSet, cards []entity.Card, req dto.IngestCardRequest) (entity.Card, string) {
	var target entity.Card
	incoming := req.Card
	if req.Observation.Source == entity.SourceTCGCollector && set.UpdatedBy != entity.SourceTCGCollector && strings.HasPrefix(incoming.Name, "Basic ") && strings.HasSuffix(incoming.Name, " Energy") {
		return entity.Card{}, "unproven-legacy-number"
	}
	for _, card := range cards {
		if req.Observation.Source == entity.SourceTCGCollector && set.UpdatedBy != entity.SourceTCGCollector && incoming.Name == "Victory Symbol" && catalogidentity.SetCode(card.LocalID) == catalogidentity.SetCode(set.Code) {
			return entity.Card{}, "unproven-legacy-number"
		}
		if equivalentSourceNumber(card.LocalID, incoming.LocalID) {
			if !target.IsZero() {
				return entity.Card{}, "multiple-number-matches"
			}
			target = card
		}
	}
	// Promo numbers reused for distinct designs cannot establish identity, even on the first observation.
	if req.Observation.ReusedNumber || catalogidentity.SetCode(incoming.LocalID) == catalogidentity.SetCode(set.Code) || incoming.LocalID == "M-P" {
		return entity.Card{}, "number-reused-by-source"
	}
	if !target.IsZero() {
		return target, ""
	}
	_, numeric := catalogidentity.NumericCardID(incoming.LocalID)
	for _, card := range cards {
		a, _, slashA := strings.Cut(card.LocalID, "/")
		b, _, slashB := strings.Cut(incoming.LocalID, "/")
		if (slashA && a == incoming.LocalID) || (slashB && b == card.LocalID) {
			return entity.Card{}, "unproven-legacy-number"
		}
		_, existingNumeric := catalogidentity.NumericCardID(card.LocalID)
		if req.Observation.Source == entity.SourcePokemonAsia && !numeric && existingNumeric && card.CreatedBy == entity.SourceTCGCollector && incoming.Category == "Energi" {
			return entity.Card{}, "unproven-legacy-number"
		}
	}
	return target, ""
}

func (s *cardIngestionService) ListSources(ctx context.Context, req dto.CardSourceListRequest) ([]dto.CardSourceRecord, error) {
	if req.ExpansionSetID == uuid.Nil {
		return nil, ungerr.ValidationError("Source records require an Expansion Set")
	}
	records, err := s.sources.ListForSet(ctx, req.ExpansionSetID)
	if err != nil {
		return nil, err
	}
	out := ezutil.MapSlice(records, mapper.ToCardSourceRecord)
	finalCards := map[uuid.UUID]bool{}
	for _, record := range out {
		if record.Final && record.CardID != nil {
			finalCards[*record.CardID] = true
		}
	}
	for i, record := range out {
		if record.CardID != nil && finalCards[*record.CardID] && record.Work != "review" {
			out[i].Work = "final"
		}
	}
	return out, nil
}

// Unchanged saved observations need no full Card reads, including raw source pages.
func (s *cardIngestionService) ObserveCollector(ctx context.Context, req dto.ObserveCollectorRequest) error {
	if req.ExpansionSetID == uuid.Nil {
		return ungerr.ValidationError("Source observations require an Expansion Set")
	}
	return s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: req.ExpansionSetID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if set.IsZero() {
			return ungerr.NotFoundError("Source observation set not found")
		}
		cards, err := s.cards.ListImageStatesInSet(ctx, set.ID)
		if err != nil {
			return err
		}
		records, err := s.sources.ListCollectorObservations(ctx, set.ID)
		if err != nil {
			return err
		}
		bySource := make(map[string]entity.CardSourceRecord, len(records))
		for _, record := range records {
			bySource[record.UpstreamID] = record
		}
		byCard := make(map[uuid.UUID]entity.Card, len(cards))
		for _, card := range cards {
			byCard[card.ID] = card
		}
		for _, item := range req.Cards {
			if item.Observation.Source != entity.SourceTCGCollector {
				return ungerr.ValidationError("Collector observation has another Source")
			}
			record, known := bySource[item.Observation.UpstreamID]
			unchanged := known && record.Number == item.Observation.Number && record.ReferenceURL == item.Observation.ReferenceURL && record.ImageURL == item.Card.SourceImageURL
			if unchanged && record.Reason != "" {
				continue
			}
			if unchanged && record.CardID != nil && !item.Observation.ReusedNumber {
				if card, found := byCard[*record.CardID]; found && !collectorImageObservationChanges(card, item.Card.SourceImageURL) {
					continue
				}
			}
			item.Card.ExpansionSetID = set.ID
			if _, err := s.Save(ctx, item); err != nil {
				return err
			}
		}
		return nil
	})
}
