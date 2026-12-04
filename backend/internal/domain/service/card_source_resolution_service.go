package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

func sourceReviewVersion(records []entity.CardSourceRecord, cards []entity.Card) (string, error) {
	records = append([]entity.CardSourceRecord(nil), records...)
	cards = append([]entity.Card(nil), cards...)
	for i := range records {
		records[i].BaseEntity = crud.BaseEntity{ID: records[i].ID}
		if records[i].Card != nil {
			card := *records[i].Card
			card.BaseEntity = crud.BaseEntity{ID: card.ID}
			records[i].Card = &card
		}
	}
	for i := range cards {
		cards[i].BaseEntity = crud.BaseEntity{ID: cards[i].ID}
	}
	sort.Slice(cards, func(i, j int) bool { return cards[i].ID.String() < cards[j].ID.String() })
	body, err := json.Marshal(struct {
		Records []entity.CardSourceRecord
		Cards   []entity.Card
	}{records, cards})
	if err != nil {
		return "", ungerr.Wrap(err, "encoding source review evidence")
	}
	return fmt.Sprintf("%x", sha256.Sum256(body)), nil
}

func (s *cardIngestionService) Resolve(ctx context.Context, req dto.CardSourceResolution) (dto.CardSourceRecord, error) {
	var out dto.CardSourceRecord
	if req.ID == uuid.Nil || req.ExpansionSetID == uuid.Nil || req.ReviewVersion == "" || (req.Decision != "same" && req.Decision != "different" && req.Decision != "pending") || (req.Decision == "same" && (req.CardID == nil || *req.CardID == uuid.Nil)) || (req.Decision != "same" && req.CardID != nil) {
		return out, ungerr.ValidationError("Choose same, different or pending with current source evidence")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: req.ExpansionSetID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if set.IsZero() {
			return ungerr.NotFoundError("Source review set not found")
		}
		// Lock source evidence before Cards, as image writers do. The owning set serializes ingestion.
		if _, err := s.sources.FindAll(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{ExpansionSetID: set.ID}, ForUpdate: true}); err != nil {
			return err
		}
		if _, err := s.cards.ListIdentitiesInSet(ctx, set.ID, true); err != nil {
			return err
		}
		record, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: req.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if record.IsZero() || record.ExpansionSetID != set.ID {
			return ungerr.NotFoundError("Source review not found")
		}
		sameTarget := (req.CardID == nil && record.DecisionCardID == nil) || (req.CardID != nil && record.DecisionCardID != nil && *req.CardID == *record.DecisionCardID)
		if record.Decision == req.Decision && record.ReviewedVersion == req.ReviewVersion && sameTarget {
			out = mapper.ToCardSourceRecord(record)
			return nil
		}
		current, err := s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: set.ID})
		if err != nil {
			return err
		}
		for _, source := range current {
			if source.ID == record.ID && source.ReviewVersion != req.ReviewVersion {
				return ungerr.ConflictError("Source evidence changed; refresh the review before deciding")
			}
		}
		if record.Decision != "" && record.Decision != "pending" {
			return ungerr.ConflictError("This source decision is already resolved")
		}
		record.Decision, record.DecisionCardID, record.ReviewedVersion = req.Decision, req.CardID, req.ReviewVersion
		if req.Decision == "pending" {
			if record.CardID != nil {
				return ungerr.ConflictError("Only unlinked source records can stay pending")
			}
			record.Reason = "review-pending"
		} else {
			var target entity.Card
			if req.Decision == "same" {
				target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: *req.CardID}}, ForUpdate: true})
				if err != nil {
					return err
				}
				if target.IsZero() || target.ExpansionSetID != set.ID {
					return ungerr.ConflictError("Choose an existing Card in this Expansion Set")
				}
			}
			if record.CardID != nil {
				if req.Decision != "same" || *record.CardID == target.ID {
					return ungerr.ConflictError("Only unlinked source records can be resolved")
				}
				record.Reason = "card-merge-required"
			} else {
				observed := record.ObservedCard
				metadataReady := observed.ExpansionSetID == set.ID && observed.LocalID != "" && observed.RarityID != uuid.Nil
				if req.Decision == "different" && metadataReady {
					observed.BaseEntity = crud.BaseEntity{}
					observed.CreatedBy, observed.UpdatedBy = record.Source, record.Source
					target, err = s.cards.Insert(ctx, observed)
					if err != nil {
						return err
					}
				}
				if target.IsZero() {
					record.Reason = "metadata-unavailable"
				} else {
					record.CardID, record.AcceptedExpansionSetID, record.AcceptedNumber = &target.ID, &set.ID, record.Number
					record.Reason = ""
				}
			}
		}
		record, err = s.sources.Update(ctx, record)
		if err != nil {
			return err
		}
		if record.CardID != nil && record.Reason == "" && record.ObservedCard.ExpansionSetID == set.ID && record.ObservedCard.LocalID != "" {
			// Reuse ingestion's metadata ownership and Admin protections for approved links.
			if _, err := s.Save(ctx, dto.IngestCardRequest{Card: record.ObservedCard, Observation: dto.CardSourceObservation{Source: record.Source, UpstreamID: record.UpstreamID, Number: record.Number, ReferenceURL: record.ReferenceURL}}); err != nil {
				return err
			}
			record, err = s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: record.ID}}})
			if err != nil {
				return err
			}
		}
		out = mapper.ToCardSourceRecord(record)
		return nil
	})
	return out, err
}
