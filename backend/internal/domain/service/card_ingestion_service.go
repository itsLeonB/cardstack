package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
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
	PreviewReviews(context.Context, dto.CardReviewBatchRequest) (dto.CardReviewBatchPreview, error)
	ResolveReviews(context.Context, dto.CardReviewBatchRequest) (dto.CardReviewBatchResult, error)
	ListReviews(context.Context, dto.CardReviewListRequest) ([]dto.CardSourceRecord, dto.CardReviewMeta, error)
	TrackSource(context.Context, dto.CardSourceDiscovery) error
	PreviewBackfill(context.Context, dto.CardBackfillRequest) (dto.CardBackfillPreview, error)
	ApplyBackfill(context.Context, dto.CardBackfillRequest) (dto.CardBackfillPreview, error)
	Repair(context.Context, dto.IngestCardRequest) (dto.IngestCardResult, error)
	Resolve(context.Context, dto.CardSourceResolution) (dto.CardSourceRecord, error)
	Save(context.Context, dto.IngestCardRequest) (dto.IngestCardResult, error)
	ObserveCollector(context.Context, dto.ObserveCollectorRequest) error
	ListSources(context.Context, dto.CardSourceListRequest) ([]dto.CardSourceRecord, error)
}

type cardIngestionService struct {
	transactor crud.Transactor
	sets       crud.Repository[entity.ExpansionSet]
	cards      repository.CardRepository
	sources    repository.CardSourceRepository
	reader     CardImageReader
	embeddings crud.Repository[entity.CardEmbedding]
	store      objectstore.ObjectStore
	images     mapper.ImageHost
}

func NewCardIngestionService(transactor crud.Transactor, sets crud.Repository[entity.ExpansionSet], cards repository.CardRepository, sources repository.CardSourceRepository, reader CardImageReader, embeddings crud.Repository[entity.CardEmbedding], store objectstore.ObjectStore, images mapper.ImageHost) CardIngestionService {
	return &cardIngestionService{transactor: transactor, sets: sets, cards: cards, sources: sources, reader: reader, embeddings: embeddings, store: store, images: images}
}

type sourceAssessment struct {
	request          dto.IngestCardRequest
	set              entity.ExpansionSet
	record           entity.CardSourceRecord
	target           entity.Card
	reason           string
	reviewedDistinct bool
	imageFailed      bool
}

func (s *cardIngestionService) observeSource(ctx context.Context, assessment sourceAssessment) (sourceAssessment, error) {
	card, observation, set := assessment.request.Card, assessment.request.Observation, assessment.set
	record, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{Source: observation.Source, UpstreamID: observation.UpstreamID}, ForUpdate: true})
	if err != nil {
		return assessment, err
	}
	if record.IsZero() {
		record.Source, record.UpstreamID = observation.Source, observation.UpstreamID
	}
	if len(record.DecisionHistory) == 0 && (record.Decision == "same" || record.Decision == "different") {
		prior, err := s.decisionEvidence(ctx, record)
		if err != nil {
			return assessment, err
		}
		record.DecisionHistory = append(record.DecisionHistory, prior)
	}
	assessment.reviewedDistinct = record.Decision == "different" && record.ExpansionSetID == set.ID && equivalentSourceNumber(record.Number, observation.Number)
	card.BaseEntity = crud.BaseEntity{}
	record.ObservedCard = card
	record.ReusedNumber = record.ReusedNumber || observation.ReusedNumber
	if card.Name != "" {
		record.Name = card.Name
	}
	record.ExpansionSetID, record.Number, record.ReferenceURL = set.ID, observation.Number, observation.ReferenceURL
	if record.ImageURL != card.SourceImageURL {
		record.ImageURL, record.ImageState = card.SourceImageURL, "unknown"
	}
	assessment.record = record
	assessment.request.Card = card
	return assessment, nil
}

func (s *cardIngestionService) assessSource(ctx context.Context, assessment sourceAssessment) (sourceAssessment, error) {
	req, set, record := assessment.request, assessment.set, assessment.record
	card, observation := req.Card, req.Observation
	var err error
	var target entity.Card
	reason := record.HoldReason()
	if record.RoutineWork() != "review" {
		reason = ""
	}
	if record.CardID != nil {
		if record.AcceptedExpansionSetID == nil || *record.AcceptedExpansionSetID != set.ID || !equivalentSourceNumber(record.AcceptedNumber, observation.Number) {
			reason = "source-identity-changed"
		}
		if reason == "" {
			target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: *record.CardID}}, ForUpdate: true})
			if err != nil {
				return assessment, err
			}
			if target.IsZero() || target.ExpansionSetID != set.ID {
				reason = "linked-card-moved"
			}
		}
	} else if reason == "" && !assessment.reviewedDistinct {
		cards, err := s.cards.ListIdentitiesInSet(ctx, set.ID, false)
		if err != nil {
			return assessment, err
		}
		knownRecords, err := s.sources.ListNumberIdentities(ctx, set.ID)
		if err != nil {
			return assessment, err
		}
		seenNumbers := map[string]string{observation.Source: observation.UpstreamID}
		for _, known := range knownRecords {
			if !equivalentSourceNumber(known.Number, observation.Number) {
				continue
			}
			if previous, found := seenNumbers[known.Source]; known.ReusedNumber || (found && previous != known.UpstreamID) {
				record.ReusedNumber = true
			}
			seenNumbers[known.Source] = known.UpstreamID
		}
		req.Observation.ReusedNumber = record.ReusedNumber
		target, reason = sourceCardTarget(set, cards, req)
		record.Candidates = nil
		if reason != "" {
			for _, candidate := range cards {
				if equivalentSourceNumber(candidate.LocalID, observation.Number) {
					record.Candidates = append(record.Candidates, entity.CardDuplicateCandidate{CardID: &candidate.ID, Source: candidate.CreatedBy, Number: candidate.LocalID, Name: candidate.Name, ImageURL: candidate.SourceImageURL, Reason: reason})
				}
			}
		}
		if target.IsZero() && (reason == "" || reason == "number-reused-by-source") {
			numberReason := reason
			record, reason, err = s.checkDuplicates(ctx, dto.CardDuplicateCheck{Card: card, Record: record, Cards: cards, ImageSource: req.ImageSource})
			assessment.imageFailed = reason == "comparison-image-failed"
			if numberReason != "" {
				reason = numberReason
			}
			if err != nil {
				return assessment, err
			}
		}
		if !target.IsZero() && reason == "" {
			for _, linked := range knownRecords {
				if linked.Source != observation.Source || linked.CardID == nil || *linked.CardID != target.ID {
					continue
				}
				reason = "number-reused-by-source"
				record.Candidates = append(record.Candidates, entity.CardDuplicateCandidate{CardID: &target.ID, SourceRecordID: &linked.ID, Source: linked.Source, UpstreamID: linked.UpstreamID, Number: linked.Number, Name: linked.Name, ImageURL: linked.ImageURL, ReferenceURL: linked.ReferenceURL, Reason: reason, Method: "printed-number"})
			}
		}
	}
	if reason == "" && observation.ReusedNumber && record.CardID == nil && !assessment.reviewedDistinct {
		reason = "number-reused-by-source"
	}
	if record.Reason == "metadata-unavailable" && card.RarityID == uuid.Nil {
		reason = "metadata-unavailable"
	}
	if reason == "" && target.IsZero() && card.RarityID == uuid.Nil {
		reason = "metadata-unavailable"
	}
	assessment.record, assessment.target, assessment.reason = record, target, reason
	return assessment, nil
}

// writeCard runs only after a fresh assessment in Save's transaction; its set and source locks stay held.
func (s *cardIngestionService) writeCard(ctx context.Context, assessment sourceAssessment) (dto.IngestCardResult, error) {
	card, observation := assessment.request.Card, assessment.request.Observation
	record, target := assessment.record, assessment.target
	result := dto.IngestCardResult{State: "held"}
	var err error
	if target.IsZero() {
		card.CreatedBy, card.UpdatedBy = observation.Source, observation.Source
		target, err = s.cards.Insert(ctx, card)
		if err != nil {
			return result, err
		}
		result.State, result.Outcome = "success", "created"
	} else {
		if record.CardID == nil {
			target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: target.ID}}, ForUpdate: true})
			if err != nil {
				return result, err
			}
		}
		result.State, result.Outcome = "skipped", "skipped"
		if observation.Source == entity.SourcePokemonAsia {
			target.SourceImageURL = card.SourceImageURL
			if target.UpdatedBy == entity.SourceTCGCollector && card.RarityID != uuid.Nil {
				if !equivalentSourceNumber(target.LocalID, card.LocalID) {
					target.LocalID = card.LocalID
				}
				target.Name, target.Category = card.Name, card.Category
				target.Illustrator, target.Tags, target.RarityID = card.Illustrator, card.Tags, card.RarityID
				target.Attributes, target.Raw, target.UpdatedBy = card.Attributes, card.Raw, entity.SourcePokemonAsia
				result.State, result.Outcome = "success", "takeover"
			}
		} else if collectorImageObservationChanges(target, card.SourceImageURL) {
			target.SourceImageURL = card.SourceImageURL
		}
		target, err = s.cards.Update(ctx, target)
		if err != nil {
			return result, err
		}
	}
	result.Card = target
	return result, nil
}

// Repair applies safe existing-Card changes and leaves new identities for Save.
func (s *cardIngestionService) TrackSource(ctx context.Context, req dto.CardSourceDiscovery) error {
	if req.ExpansionSetID == uuid.Nil || req.UpstreamID == "" || (req.Source != entity.SourcePokemonAsia && req.Source != entity.SourceTCGCollector) {
		return ungerr.ValidationError("Source discovery needs a set and source record ID")
	}
	return s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: req.ExpansionSetID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if set.IsZero() {
			return ungerr.NotFoundError("Source discovery set not found")
		}
		record, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{Source: req.Source, UpstreamID: req.UpstreamID}, ForUpdate: true})
		if err != nil {
			return err
		}
		// Discovery cannot change a saved observation or its accepted link.
		if !record.IsZero() {
			return nil
		}
		_, err = s.sources.Insert(ctx, entity.CardSourceRecord{Source: req.Source, UpstreamID: req.UpstreamID, ExpansionSetID: set.ID, ReferenceURL: req.ReferenceURL, Reason: "metadata-unavailable", ObservedCard: entity.Card{ExpansionSetID: set.ID, RarityID: req.RarityID}})
		return err
	})
}

func (s *cardIngestionService) Repair(ctx context.Context, req dto.IngestCardRequest) (dto.IngestCardResult, error) {
	return s.save(ctx, req, false)
}

func (s *cardIngestionService) Save(ctx context.Context, req dto.IngestCardRequest) (dto.IngestCardResult, error) {
	return s.save(ctx, req, true)
}

func (s *cardIngestionService) save(ctx context.Context, req dto.IngestCardRequest, create bool) (dto.IngestCardResult, error) {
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
		assessment, err := s.observeSource(ctx, sourceAssessment{request: req, set: set})
		if err != nil {
			return err
		}
		assessment, err = s.assessSource(ctx, assessment)
		if err != nil {
			return err
		}
		record, reason := assessment.record, assessment.reason
		if reason == "" && assessment.target.IsZero() && !create {
			result.State = "deferred"
		} else if reason == "" {
			result, err = s.writeCard(ctx, assessment)
			if err != nil {
				return err
			}
			record.CardID, record.AcceptedExpansionSetID, record.AcceptedNumber = &result.Card.ID, &set.ID, observation.Number
		}
		if len(record.Candidates) > 0 {
			evidence, err := s.sources.ListNumberIdentities(ctx, set.ID)
			if err != nil {
				return err
			}
			for i := range record.Candidates {
				candidate := &record.Candidates[i]
				if candidate.SourceRecordID != nil || candidate.CardID == nil {
					continue
				}
				for _, source := range evidence {
					if source.CardID != nil && *source.CardID == *candidate.CardID {
						candidate.SourceRecordID, candidate.Source, candidate.UpstreamID = &source.ID, source.Source, source.UpstreamID
						candidate.Number, candidate.ImageURL, candidate.ReferenceURL = source.Number, source.ImageURL, source.ReferenceURL
						if source.Name != "" {
							candidate.Name = source.Name
						}
						break
					}
				}
			}
		}
		record.ReusedNumber = record.ReusedNumber || reason == "number-reused-by-source" || reason == "multiple-number-matches"
		if record.Decision == "different" && reason == "" && len(record.DecisionHistory) > 0 {
			prior := &record.DecisionHistory[len(record.DecisionHistory)-1]
			if prior.CardID == nil {
				prior.CardID = record.CardID
			}
		}
		record.Reason, result.Reason = reason, reason
		result.RetryableError = assessment.imageFailed
		record.ComparisonFailed = assessment.imageFailed
		if reason != "" {
			result.State = "held"
		}
		if record.IsZero() {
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
	for _, card := range cards {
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
	for _, card := range cards {
		a, _, slashA := strings.Cut(card.LocalID, "/")
		b, _, slashB := strings.Cut(incoming.LocalID, "/")
		if (slashA && a == incoming.LocalID) || (slashB && b == card.LocalID) {
			return entity.Card{}, "unproven-legacy-number"
		}
	}
	return target, ""
}

func (s *cardIngestionService) ListReviews(ctx context.Context, req dto.CardReviewListRequest) ([]dto.CardSourceRecord, dto.CardReviewMeta, error) {
	out := []dto.CardSourceRecord{}
	var meta dto.CardReviewMeta
	if req.View == "" {
		req.View = "pending"
	}
	if req.View != "pending" && req.View != "saved" {
		return nil, meta, ungerr.ValidationError("choose pending or saved card reviews")
	}
	req.Page, req.Limit = normalizePagination(req.Page, req.Limit)
	err := s.sources.WithReadSnapshot(ctx, func(ctx context.Context) error {
		selected, counts, err := s.sources.ListReviewPage(ctx, req)
		if err != nil {
			return err
		}
		meta = counts
		contexts := map[uuid.UUID][]dto.CardSourceRecord{}
		for _, selection := range selected {
			records, found := contexts[selection.ExpansionSetID]
			if !found {
				// Review versions and duplicate evidence use the complete set, never just this page.
				records, err = s.listSourceEvidence(ctx, dto.CardSourceListRequest{ExpansionSetID: selection.ExpansionSetID}, map[uuid.UUID]entity.Card{})
				if err != nil {
					return err
				}
				contexts[selection.ExpansionSetID] = records
			}
			for _, record := range records {
				if record.ID == selection.ID {
					out = append(out, record)
					break
				}
			}
		}
		return nil
	})
	return out, meta, err
}

func (s *cardIngestionService) ListSources(ctx context.Context, req dto.CardSourceListRequest) ([]dto.CardSourceRecord, error) {
	return s.listSources(ctx, req, map[uuid.UUID]entity.Card{})
}

func (s *cardIngestionService) listSources(ctx context.Context, req dto.CardSourceListRequest, hydrated map[uuid.UUID]entity.Card) ([]dto.CardSourceRecord, error) {
	if req.ExpansionSetID == uuid.Nil && req.Source == "" {
		out := []dto.CardSourceRecord{}
		err := s.sources.WithReadSnapshot(ctx, func(ctx context.Context) error {
			sets, err := s.sets.FindAll(ctx, crud.Specification[entity.ExpansionSet]{})
			if err != nil {
				return err
			}
			for _, set := range sets {
				records, err := s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: set.ID, Routine: req.Routine})
				if err != nil {
					return err
				}
				for _, record := range records {
					// Moved observations also appear with their accepted Card; list each only in its current set.
					if record.ExpansionSetID == set.ID {
						out = append(out, record)
					}
				}
			}
			return nil
		})
		return out, err
	}
	records, err := s.listSourceEvidence(ctx, req, hydrated)
	if err != nil {
		return nil, err
	}
	if req.Routine {
		return records, nil
	}
	contexts := map[uuid.UUID][]dto.CardSourceRecord{req.ExpansionSetID: records}
	for i, record := range records {
		if record.ExpansionSetID == req.ExpansionSetID {
			continue
		}
		current, found := contexts[record.ExpansionSetID]
		if !found {
			current, err = s.listSourceEvidence(ctx, dto.CardSourceListRequest{ExpansionSetID: record.ExpansionSetID}, hydrated)
			if err != nil {
				return nil, err
			}
			contexts[record.ExpansionSetID] = current
		}
		// A moved observation resolves in its current set, even when listed with its accepted Card.
		for _, source := range current {
			if source.ID == record.ID {
				records[i] = source
				break
			}
		}
	}
	return records, nil
}

func (s *cardIngestionService) listSourceEvidence(ctx context.Context, req dto.CardSourceListRequest, hydrated map[uuid.UUID]entity.Card) ([]dto.CardSourceRecord, error) {
	if req.ExpansionSetID == uuid.Nil && !req.Routine {
		return nil, ungerr.ValidationError("Source records require an Expansion Set")
	}
	var records []entity.CardSourceRecord
	var err error
	if req.Routine {
		records, err = s.sources.ListForSelection(ctx, req)
	} else {
		records, err = s.sources.ListForSet(ctx, req.ExpansionSetID)
	}
	if err != nil {
		return nil, err
	}
	version := ""
	if !req.Routine {
		for i, record := range records {
			if record.HoldReason() != "number-reused-by-source" && record.HoldReason() != "multiple-number-matches" {
				continue
			}
			for _, other := range records {
				if other.ID == record.ID || other.ExpansionSetID != record.ExpansionSetID || !equivalentSourceNumber(record.Number, other.Number) {
					continue
				}
				known := false
				for _, candidate := range record.Candidates {
					if candidate.SourceRecordID != nil && *candidate.SourceRecordID == other.ID {
						known = true
						break
					}
				}
				if !known {
					records[i].Candidates = append(records[i].Candidates, entity.CardDuplicateCandidate{CardID: other.CardID, SourceRecordID: &other.ID, Source: other.Source, UpstreamID: other.UpstreamID, Number: other.Number, Name: other.Name, ImageURL: other.ImageURL, ReferenceURL: other.ReferenceURL, Reason: record.HoldReason(), Method: "printed-number"})
				}
			}
		}
		cards, err := s.cards.FindAll(ctx, crud.Specification[entity.Card]{Model: entity.Card{ExpansionSetID: req.ExpansionSetID}})
		if err != nil {
			return nil, err
		}
		if err := s.hydrateSourceCards(ctx, records, hydrated); err != nil {
			return nil, err
		}
		cardSets := map[uuid.UUID]uuid.UUID{}
		for _, card := range cards {
			cardSets[card.ID] = card.ExpansionSetID
		}
		for _, record := range records {
			if record.Card != nil {
				cardSets[record.Card.ID] = record.Card.ExpansionSetID
			}
		}
		for i := range records {
			for j := range records[i].Candidates {
				candidate := &records[i].Candidates[j]
				if candidate.CardID != nil {
					setID, found := cardSets[*candidate.CardID]
					if !found {
						card := hydrated[*candidate.CardID]
						setID = card.ExpansionSetID
						cardSets[*candidate.CardID] = setID
					}
					if setID != uuid.Nil {
						candidate.ExpansionSetID = &setID
					}
				} else if candidate.SourceRecordID != nil {
					for _, source := range records {
						if source.ID == *candidate.SourceRecordID {
							setID := source.ExpansionSetID
							candidate.ExpansionSetID = &setID
							break
						}
					}
				}
			}
		}
		version, err = sourceReviewVersion(records, cards)
		if err != nil {
			return nil, err
		}
	}
	out := ezutil.MapSlice(records, mapper.ToCardSourceRecord)
	for i := range out {
		out[i].ReviewVersion = version
		if !req.Routine && records[i].Card != nil && !records[i].Card.IsZero() {
			accepted := mapper.ToAdminCard(s.images, *records[i].Card)
			out[i].AcceptedCard = &accepted
		}
	}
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
			if unchanged && record.RoutineWork() == "review" {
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

func (s *cardIngestionService) decisionEvidence(ctx context.Context, record entity.CardSourceRecord) (entity.CardSourceDecision, error) {
	sources, err := s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: record.ExpansionSetID})
	if err != nil {
		return entity.CardSourceDecision{}, err
	}
	for _, source := range sources {
		if source.ID == record.ID {
			record.Candidates = source.Candidates
			break
		}
	}
	cards := map[uuid.UUID]entity.Card{}
	if err := s.hydrateSourceCards(ctx, []entity.CardSourceRecord{record}, cards); err != nil {
		return entity.CardSourceDecision{}, err
	}
	return s.sourceDecisionEvidence(record, cards), nil
}

func (s *cardIngestionService) hydrateSourceCards(ctx context.Context, records []entity.CardSourceRecord, cards map[uuid.UUID]entity.Card) error {
	ids := []uuid.UUID{}
	add := func(id *uuid.UUID) {
		if id != nil && *id != uuid.Nil {
			if _, found := cards[*id]; !found {
				cards[*id] = entity.Card{}
				ids = append(ids, *id)
			}
		}
	}
	for _, record := range records {
		add(record.CardID)
		add(record.DecisionCardID)
		for _, candidate := range record.Candidates {
			add(candidate.CardID)
		}
	}
	loaded, err := s.cards.CardsByIDs(ctx, ids)
	if err != nil {
		return err
	}
	for _, card := range loaded {
		cards[card.ID] = card
	}
	return nil
}

func (s *cardIngestionService) sourceDecisionEvidence(record entity.CardSourceRecord, cards map[uuid.UUID]entity.Card) entity.CardSourceDecision {
	prior := entity.CardSourceDecision{Decision: record.Decision, CardID: record.DecisionCardID, ReviewVersion: record.ReviewedVersion, Source: record.Source, UpstreamID: record.UpstreamID, ExpansionSetID: record.ExpansionSetID, Number: record.Number, Name: record.Name, ReferenceURL: record.ReferenceURL, ImageURL: record.ImageURL, Reason: record.Reason, Observation: record.ObservedCard, Candidates: record.Candidates, AcceptedCardID: record.CardID, AcceptedExpansionSetID: record.AcceptedExpansionSetID, AcceptedNumber: record.AcceptedNumber}
	if record.DecisionCardID != nil {
		card := cards[*record.DecisionCardID]
		if !card.IsZero() {
			prior.DecisionCard = &card
		}
	}
	if record.CardID != nil {
		card := cards[*record.CardID]
		if !card.IsZero() {
			prior.AcceptedCard = &card
		}
	}
	prior.ImageState, prior.ValidatedImageVersion, prior.HostedImageVersion, prior.HostedImageKey = record.ImageState, record.ValidatedImageVersion, record.HostedImageVersion, record.HostedImageKey
	prior.LocalImageVersion, prior.LocalImageEvidence, prior.ReusedNumber = record.LocalImageVersion, record.LocalImageEvidence, record.ReusedNumber
	for _, candidate := range prior.Candidates {
		if candidate.CardID == nil {
			continue
		}
		card := cards[*candidate.CardID]
		if !card.IsZero() {
			prior.CandidateCards = append(prior.CandidateCards, card)
		}
	}
	return prior
}

func sourceReviewVersion(records []entity.CardSourceRecord, cards []entity.Card) (string, error) {
	records = append([]entity.CardSourceRecord(nil), records...)
	cards = append([]entity.Card(nil), cards...)
	for i := range records {
		records[i].BaseEntity = crud.BaseEntity{ID: records[i].ID}
		// The receipt hashes the applied evidence, not itself.
		records[i].ResolvedVersion = ""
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
	if req.ID == uuid.Nil || req.ExpansionSetID == uuid.Nil || req.ReviewVersion == "" || (req.Decision != "same" && req.Decision != "different" && req.Decision != "pending" && req.Decision != "reopen") || (req.Decision == "same" && (req.CardID == nil || *req.CardID == uuid.Nil)) || (req.Decision != "same" && req.CardID != nil) {
		return out, ungerr.ValidationError("Choose same, different, pending or reopen with current source evidence")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		initial, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: req.ID}}})
		if err != nil {
			return err
		}
		if initial.IsZero() || initial.ExpansionSetID != req.ExpansionSetID {
			return ungerr.NotFoundError("Source review not found")
		}
		setIDs := []uuid.UUID{req.ExpansionSetID}
		if initial.AcceptedExpansionSetID != nil && *initial.AcceptedExpansionSetID != req.ExpansionSetID {
			setIDs = append(setIDs, *initial.AcceptedExpansionSetID)
		}
		// Source updates check both set foreign keys; opposite moves need the same lock order.
		sort.Slice(setIDs, func(i, j int) bool { return setIDs[i].String() < setIDs[j].String() })
		var set entity.ExpansionSet
		for _, id := range setIDs {
			locked, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: id}}, ForUpdate: true})
			if err != nil {
				return err
			}
			if locked.IsZero() {
				return ungerr.NotFoundError("Source review set not found")
			}
			if id == req.ExpansionSetID {
				set = locked
			}
		}
		// Lock source evidence before Cards, as image writers do. The owning set serializes ingestion.
		if _, err := s.sources.FindAll(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{ExpansionSetID: set.ID}, ForUpdate: true}); err != nil {
			return err
		}
		record, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: req.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if record.IsZero() || record.ExpansionSetID != set.ID {
			return ungerr.NotFoundError("Source review not found")
		}
		if record.Number == "" {
			return ungerr.ValidationError("Retry source ingestion before reviewing identity")
		}
		if record.AcceptedExpansionSetID != nil && *record.AcceptedExpansionSetID != set.ID && (initial.AcceptedExpansionSetID == nil || *initial.AcceptedExpansionSetID != *record.AcceptedExpansionSetID) {
			return ungerr.ConflictError("Source evidence changed; refresh the review before deciding")
		}
		if _, err := s.cards.ListIdentitiesInSet(ctx, set.ID, true); err != nil {
			return err
		}
		if record.CardID != nil {
			if _, err := s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: *record.CardID}}, ForUpdate: true}); err != nil {
				return err
			}
		}
		current, err := s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: set.ID})
		if err != nil {
			return err
		}
		var version string
		for _, source := range current {
			if source.ID == record.ID {
				version, out = source.ReviewVersion, source
				break
			}
		}
		decision := req.Decision
		if decision == "reopen" {
			decision = "pending"
		}
		sameTarget := (req.CardID == nil && record.DecisionCardID == nil) || (req.CardID != nil && record.DecisionCardID != nil && *req.CardID == *record.DecisionCardID)
		if record.Decision == decision && record.ReviewedVersion == req.ReviewVersion && sameTarget && record.ResolvedVersion == version {
			return nil
		}
		if version != req.ReviewVersion {
			return ungerr.ConflictError("Source evidence changed; refresh the review before deciding")
		}
		record, err = s.applySourceResolution(ctx, req, record, set, nil)
		if err != nil {
			return err
		}
		current, err = s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: set.ID})
		if err != nil {
			return err
		}
		for _, source := range current {
			if source.ID == record.ID {
				record.ResolvedVersion, out = source.ReviewVersion, source
				break
			}
		}
		_, err = s.sources.Update(ctx, record)
		return err
	})
	return out, err
}

func (s *cardIngestionService) applySourceResolution(ctx context.Context, req dto.CardSourceResolution, record entity.CardSourceRecord, set entity.ExpansionSet, evidence *entity.CardSourceDecision) (out entity.CardSourceRecord, err error) {
	decision := req.Decision
	if decision == "reopen" {
		decision = "pending"
	}
	if req.Decision == "reopen" {
		if record.Decision != "same" && record.Decision != "different" {
			return out, ungerr.ConflictError("Only saved source decisions can be reopened")
		}
		if len(record.DecisionHistory) == 0 {
			prior, err := s.decisionEvidence(ctx, record)
			if err != nil {
				return out, err
			}
			record.DecisionHistory = append(record.DecisionHistory, prior)
		}
	} else if record.Decision != "" && record.Decision != "pending" {
		return out, ungerr.ConflictError("This source decision is already resolved; reopen it first")
	}
	if decision == "same" || decision == "different" {
		prior := evidence
		if prior == nil {
			decisionRecord := record
			decisionRecord.Decision, decisionRecord.DecisionCardID, decisionRecord.ReviewedVersion = decision, req.CardID, req.ReviewVersion
			value, err := s.decisionEvidence(ctx, decisionRecord)
			if err != nil {
				return out, err
			}
			prior = &value
		}
		record.DecisionHistory = append(record.DecisionHistory, *prior)
		evidence = prior
	}
	record.Decision, record.DecisionCardID, record.ReviewedVersion = decision, req.CardID, req.ReviewVersion
	if decision == "pending" {
		record.Reason = "review-pending"
	} else {
		var target entity.Card
		if decision == "same" {
			if evidence != nil && evidence.DecisionCard != nil {
				target = *evidence.DecisionCard
			} else {
				target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: *req.CardID}}, ForUpdate: true})
				if err != nil {
					return out, err
				}
			}
			if record.CardID != nil {
				accepted := record.Card
				if evidence != nil {
					accepted = evidence.AcceptedCard
				}
				if accepted == nil || accepted.IsZero() || accepted.ExpansionSetID != set.ID || record.AcceptedExpansionSetID == nil || *record.AcceptedExpansionSetID != set.ID {
					return out, ungerr.ConflictError("A source moving between Expansion Sets cannot redefine the accepted Card")
				}
			}
			if target.IsZero() || target.ExpansionSetID != set.ID {
				return out, ungerr.ConflictError("Choose an existing Card in this Expansion Set")
			}
		}
		if record.CardID != nil && decision == "same" && *record.CardID != target.ID {
			record.Reason = "card-merge-required"
		} else {
			if record.CardID != nil && decision == "same" {
				if record.Source == entity.SourcePokemonAsia && target.UpdatedBy != entity.SourceAdmin && record.ObservedCard.LocalID != "" {
					// Earlier items may have updated metadata on this shared target.
					target, err = s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: target.ID}}, ForUpdate: true})
					if err != nil {
						return out, err
					}
					target.LocalID = record.ObservedCard.LocalID
					if _, err := s.cards.Update(ctx, target); err != nil {
						return out, err
					}
				}
			}
			if decision == "different" {
				record.CardID, record.AcceptedExpansionSetID, record.AcceptedNumber = nil, nil, ""
			} else {
				record.CardID, record.AcceptedExpansionSetID, record.AcceptedNumber = &target.ID, &set.ID, record.Number
			}
			record.Reason = "metadata-unavailable"
		}
	}
	record, err = s.sources.Update(ctx, record)
	if err != nil {
		return out, err
	}
	if record.Reason == "metadata-unavailable" && record.ObservedCard.ExpansionSetID == set.ID && record.ObservedCard.LocalID != "" && record.ObservedCard.RarityID != uuid.Nil {
		// Reuse ingestion's metadata ownership and Admin protections for approved links.
		if _, err := s.Save(ctx, dto.IngestCardRequest{Card: record.ObservedCard, Observation: dto.CardSourceObservation{Source: record.Source, UpstreamID: record.UpstreamID, Number: record.Number, ReferenceURL: record.ReferenceURL}}); err != nil {
			return out, err
		}
		record, err = s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: record.ID}}})
		if err != nil {
			return out, err
		}
	}
	return record, nil
}

func (s *cardIngestionService) PreviewReviews(ctx context.Context, req dto.CardReviewBatchRequest) (dto.CardReviewBatchPreview, error) {
	var out dto.CardReviewBatchPreview
	err := s.sources.WithReadSnapshot(ctx, func(ctx context.Context) error {
		var err error
		out, err = s.previewReviews(ctx, req, map[uuid.UUID]entity.Card{})
		return err
	})
	return out, err
}

func (s *cardIngestionService) previewReviews(ctx context.Context, req dto.CardReviewBatchRequest, cards map[uuid.UUID]entity.Card) (dto.CardReviewBatchPreview, error) {
	out := dto.CardReviewBatchPreview{ExpansionSetID: req.ExpansionSetID, Decision: req.Decision, Reviews: []dto.CardReviewBatchItem{}}
	if req.ExpansionSetID == uuid.Nil || (req.Decision != "same" && req.Decision != "different") {
		return out, ungerr.ValidationError("Choose an Expansion Set and same or different Cards")
	}
	set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: req.ExpansionSetID}}})
	if err != nil {
		return out, err
	}
	if set.IsZero() {
		return out, ungerr.NotFoundError("Source review set not found")
	}
	records, err := s.listSources(ctx, dto.CardSourceListRequest{ExpansionSetID: req.ExpansionSetID}, cards)
	if err != nil {
		return out, err
	}
	rawRecords, err := s.sources.ListForSet(ctx, req.ExpansionSetID)
	if err != nil {
		return out, err
	}
	observations := map[uuid.UUID]entity.CardSourceRecord{}
	for _, record := range rawRecords {
		observations[record.ID] = record
	}
	for _, record := range records {
		if record.Work != "review" || record.Decision == "same" || record.Decision == "different" {
			continue
		}
		card := observations[record.ID].ObservedCard
		if strings.TrimSpace(record.Number) == "" || card.ExpansionSetID != record.ExpansionSetID || strings.TrimSpace(card.LocalID) == "" || strings.TrimSpace(card.Name) == "" || card.RarityID == uuid.Nil || (card.Category != "Pokémon" && card.Category != "Trainer" && card.Category != "Energi") {
			return out, ungerr.ConflictError("Every review needs complete source metadata; retry source ingestion before reviewing this set")
		}
		item := dto.CardReviewBatchItem{Review: record}
		if req.Decision == "same" {
			if record.CardID != nil && (record.AcceptedCard == nil || record.AcceptedCard.ExpansionSetID != record.ExpansionSetID) {
				return out, ungerr.ConflictError("A moved source needs individual review before choosing the same Card")
			}
			if record.AcceptedCard != nil && record.AcceptedCard.ExpansionSetID == record.ExpansionSetID {
				item.Target = record.AcceptedCard
			} else {
				for _, candidate := range record.Candidates {
					if candidate.CardID == nil || *candidate.CardID == uuid.Nil {
						continue
					}
					card := cards[*candidate.CardID]
					if !card.IsZero() && card.ExpansionSetID == record.ExpansionSetID {
						target := mapper.ToAdminCard(s.images, card)
						item.Target = &target
						break
					}
				}
			}
			if item.Target == nil {
				return out, ungerr.ConflictError("Every review needs an existing target Card in its current Expansion Set")
			}
		}
		out.Reviews = append(out.Reviews, item)
	}
	out.Count = len(out.Reviews)
	body, err := json.Marshal(out)
	if err != nil {
		return out, ungerr.Wrap(err, "encoding set review snapshot")
	}
	out.Version = fmt.Sprintf("%x", sha256.Sum256(body))
	return out, nil
}

func (s *cardIngestionService) ResolveReviews(ctx context.Context, req dto.CardReviewBatchRequest) (dto.CardReviewBatchResult, error) {
	var out dto.CardReviewBatchResult
	if req.Version == "" {
		return out, ungerr.ValidationError("Preview the set before resolving reviews")
	}
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		// Lock owning sets in the same order as single review resolution and source moves.
		records, err := s.sources.ListForSet(ctx, req.ExpansionSetID)
		if err != nil {
			return err
		}
		setIDs := map[uuid.UUID]bool{req.ExpansionSetID: true}
		current := map[uuid.UUID]bool{}
		for _, record := range records {
			current[record.ExpansionSetID] = true
		}
		for id := range current {
			contextRecords, err := s.sources.ListForSet(ctx, id)
			if err != nil {
				return err
			}
			records = append(records, contextRecords...)
		}
		for _, record := range records {
			setIDs[record.ExpansionSetID] = true
			if record.AcceptedExpansionSetID != nil {
				setIDs[*record.AcceptedExpansionSetID] = true
			}
			if record.Card != nil {
				setIDs[record.Card.ExpansionSetID] = true
			}
		}
		ids := make([]uuid.UUID, 0, len(setIDs))
		for id := range setIDs {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
		sets := map[uuid.UUID]entity.ExpansionSet{}
		for _, id := range ids {
			set, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: id}}, ForUpdate: true})
			if err != nil {
				return err
			}
			if set.IsZero() {
				return ungerr.ConflictError("Source review sets changed; preview again")
			}
			sets[id] = set
		}
		// Recheck membership before taking row locks: a source may have moved while sets locked.
		fresh, err := s.sources.ListForSet(ctx, req.ExpansionSetID)
		if err != nil {
			return err
		}
		for _, record := range fresh {
			if !setIDs[record.ExpansionSetID] || (record.AcceptedExpansionSetID != nil && !setIDs[*record.AcceptedExpansionSetID]) {
				return ungerr.ConflictError("Source review sets changed; preview again")
			}
		}
		for _, id := range ids {
			if _, err := s.sources.FindAll(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{ExpansionSetID: id}, ForUpdate: true}); err != nil {
				return err
			}
		}
		existingCards := map[uuid.UUID]bool{}
		for _, id := range ids {
			cards, err := s.cards.ListIdentitiesInSet(ctx, id, true)
			if err != nil {
				return err
			}
			for _, card := range cards {
				existingCards[card.ID] = true
			}
		}
		hydrated := map[uuid.UUID]entity.Card{}
		preview, err := s.previewReviews(ctx, req, hydrated)
		if err != nil {
			return err
		}
		if preview.Version != req.Version {
			return ungerr.ConflictError("Source evidence or review queue changed; preview again")
		}
		type preparedResolution struct {
			record   entity.CardSourceRecord
			request  dto.CardSourceResolution
			evidence entity.CardSourceDecision
		}
		prepared := make([]preparedResolution, 0, len(preview.Reviews))
		for _, item := range preview.Reviews {
			record, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: item.Review.ID}}, ForUpdate: true})
			if err != nil {
				return err
			}
			if record.IsZero() {
				return ungerr.ConflictError("Source review changed; preview again")
			}
			resolution := dto.CardSourceResolution{ID: record.ID, ExpansionSetID: record.ExpansionSetID, Decision: req.Decision, ReviewVersion: item.Review.ReviewVersion}
			if item.Target != nil {
				resolution.CardID = &item.Target.ID
			}
			decisionRecord := record
			decisionRecord.Decision, decisionRecord.DecisionCardID, decisionRecord.ReviewedVersion = req.Decision, resolution.CardID, resolution.ReviewVersion
			decisionRecord.Candidates = item.Review.Candidates
			prior := s.sourceDecisionEvidence(decisionRecord, hydrated)
			// No writes until the entire confirmed snapshot and its decision evidence are ready.
			prepared = append(prepared, preparedResolution{record: record, request: resolution, evidence: prior})
		}
		printedNumbers := map[uuid.UUID]string{}
		for _, item := range prepared {
			if req.Decision != "same" || item.request.CardID == nil || item.record.ObservedCard.LocalID == "" {
				continue
			}
			target := hydrated[*item.request.CardID]
			// Only Asia can change an unprotected target number through resolution or takeover.
			writesNumber := item.record.Source == entity.SourcePokemonAsia && target.UpdatedBy != entity.SourceAdmin && ((item.record.CardID != nil && *item.record.CardID == target.ID) || (item.record.CardID == nil && target.UpdatedBy == entity.SourceTCGCollector))
			if !writesNumber {
				continue
			}
			number := item.record.ObservedCard.LocalID
			if prior, found := printedNumbers[target.ID]; found && prior != number {
				return ungerr.ConflictError("Reviews would assign different printed numbers to the same Card; review them individually")
			}
			printedNumbers[target.ID] = number
		}
		for i := range prepared {
			item := &prepared[i]
			resolved, err := s.applySourceResolution(ctx, item.request, item.record, sets[item.record.ExpansionSetID], &item.evidence)
			if err != nil {
				return err
			}
			if req.Decision == "different" {
				if resolved.CardID == nil || existingCards[*resolved.CardID] || resolved.Reason != "" {
					return ungerr.ConflictError("Every review must create its own distinct Card; no reviews were changed")
				}
				existingCards[*resolved.CardID] = true
			}
			item.record = resolved
		}
		// Receipt versions exclude themselves, so calculate each set once after all writes.
		versions := map[uuid.UUID]string{}
		final := map[uuid.UUID]dto.CardSourceRecord{}
		for _, item := range prepared {
			if _, found := versions[item.record.ExpansionSetID]; found {
				continue
			}
			sources, err := s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: item.record.ExpansionSetID})
			if err != nil {
				return err
			}
			for _, source := range sources {
				if source.ExpansionSetID == item.record.ExpansionSetID {
					versions[source.ExpansionSetID] = source.ReviewVersion
				}
			}
		}
		for _, item := range prepared {
			item.record.ResolvedVersion = versions[item.record.ExpansionSetID]
			if _, err := s.sources.Update(ctx, item.record); err != nil {
				return err
			}
		}
		for setID := range versions {
			sources, err := s.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: setID})
			if err != nil {
				return err
			}
			for _, source := range sources {
				if source.ExpansionSetID == setID {
					final[source.ID] = source
				}
			}
		}
		out.Count = preview.Count
		out.Reviews = make([]dto.CardSourceRecord, 0, len(prepared))
		for _, item := range prepared {
			out.Reviews = append(out.Reviews, final[item.record.ID])
		}
		return nil
	})
	return out, err
}
