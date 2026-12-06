package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

func (s *cardIngestionService) PreviewBackfill(ctx context.Context, req dto.CardBackfillRequest) (dto.CardBackfillPreview, error) {
	return s.backfill(ctx, req, false)
}

func (s *cardIngestionService) ApplyBackfill(ctx context.Context, req dto.CardBackfillRequest) (dto.CardBackfillPreview, error) {
	return s.backfill(ctx, req, true)
}

// Backfill only establishes reviewed legacy identity. Ingestion must validate and host images.
func (s *cardIngestionService) backfill(ctx context.Context, req dto.CardBackfillRequest, apply bool) (dto.CardBackfillPreview, error) {
	var out dto.CardBackfillPreview
	if req.ExpansionSetID == uuid.Nil || len(req.Links) == 0 || len(req.Links) > 500 {
		return out, ungerr.ValidationError("Choose an Expansion Set and between 1 and 500 source links")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: req.ExpansionSetID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if set.IsZero() {
			return ungerr.NotFoundError("Backfill Expansion Set not found")
		}
		if _, err := s.sources.FindAll(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{ExpansionSetID: set.ID}, ForUpdate: true}); err != nil {
			return err
		}
		cards, err := s.cards.FindAll(ctx, crud.Specification[entity.Card]{Model: entity.Card{ExpansionSetID: set.ID}, ForUpdate: true})
		if err != nil {
			return err
		}
		records, err := s.sources.ListForSet(ctx, set.ID)
		if err != nil {
			return err
		}
		stateVersion, err := sourceReviewVersion(records, cards)
		if err != nil {
			return err
		}
		links, err := json.Marshal(req.Links)
		if err != nil {
			return ungerr.Wrap(err, "encoding backfill evidence")
		}
		out.Version = fmt.Sprintf("%x", sha256.Sum256(append([]byte(stateVersion), links...)))
		out.Sources, err = s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: set.ID})
		if err != nil {
			return err
		}
		counts := map[string]int{}
		for _, link := range req.Links {
			counts[link.Source+"\x00"+link.UpstreamID]++
		}
		for _, link := range req.Links {
			item := dto.CardBackfillItem{Link: link, State: "held", ImageState: "unknown"}
			var card entity.Card
			for _, current := range cards {
				if current.ID == link.CardID {
					card = current
					break
				}
			}
			switch {
			case link.Source != entity.SourcePokemonAsia && link.Source != entity.SourceTCGCollector:
				item.Reason = "unsupported-source"
			case strings.TrimSpace(link.UpstreamID) == "" || strings.TrimSpace(link.Number) == "" || strings.TrimSpace(link.ReferenceURL) == "":
				item.Reason = "missing-source-identity"
			case counts[link.Source+"\x00"+link.UpstreamID] != 1:
				item.Reason = "duplicate-manifest-identity"
			case card.IsZero():
				item.Reason = "card-not-in-set"
			case !link.SamePrintConfirmed || strings.TrimSpace(link.Evidence) == "":
				item.Reason = "printing-proof-required"
			default:
				known, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{Source: link.Source, UpstreamID: link.UpstreamID}})
				if err != nil {
					return err
				}
				if known.IsZero() {
					item.State = "ready"
				} else if known.CardID != nil && *known.CardID == card.ID && known.ExpansionSetID == set.ID && known.AcceptedExpansionSetID != nil && *known.AcceptedExpansionSetID == set.ID && equivalentSourceNumber(known.Number, link.Number) && equivalentSourceNumber(known.AcceptedNumber, link.Number) && known.HoldReason() == "" {
					item.State, item.ImageState = "linked", known.ImageState
				} else {
					item.Reason = "existing-source-requires-review"
				}
			}
			out.Items = append(out.Items, item)
		}
		if !apply {
			return nil
		}
		if req.PreviewVersion == "" || req.PreviewVersion != out.Version {
			return ungerr.ConflictError("Backfill preview is stale; preview again")
		}
		for _, item := range out.Items {
			if item.State != "ready" {
				continue
			}
			link := item.Link
			record := entity.CardSourceRecord{Source: link.Source, UpstreamID: link.UpstreamID, ExpansionSetID: set.ID, Number: link.Number, ReferenceURL: link.ReferenceURL, ImageURL: link.ImageURL, ImageState: "unknown", CardID: &link.CardID, AcceptedExpansionSetID: &set.ID, AcceptedNumber: link.Number, Decision: "same", DecisionCardID: &link.CardID, ReviewedVersion: out.Version}
			record.DecisionHistory = append(record.DecisionHistory, entity.CardSourceDecision{Decision: "same", CardID: &link.CardID, ReviewVersion: out.Version, Source: link.Source, UpstreamID: link.UpstreamID, ExpansionSetID: set.ID, Number: link.Number, ReferenceURL: link.ReferenceURL, ImageURL: link.ImageURL, ImageState: "unknown", Evidence: link.Evidence})
			if _, err := s.sources.Insert(ctx, record); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}
