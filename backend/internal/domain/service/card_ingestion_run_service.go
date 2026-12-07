package service

import (
	"context"

	"errors"
	"sync"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

	"github.com/google/uuid"
	"github.com/itsLeonB/ungerr"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
)

// CardDiscoverySource shares one source pass with repair and creation.
type CardDiscoverySource interface {
	Discover(context.Context, CardIngestionService) error
}

type CardIngestionRunService interface {
	RepairFirst(context.Context) (entity.CatalogIngestionOutcomes, error)
}

type cardIngestionRunService struct {
	identity CardIngestionService
	sources  []CardDiscoverySource
	images   *CatalogImageService
}

func NewCardIngestionRunService(identity CardIngestionService, sources []CardDiscoverySource, images *CatalogImageService) CardIngestionRunService {
	return &cardIngestionRunService{identity: identity, sources: sources, images: images}
}

type cardDiscovery struct {
	CardIngestionService
	mu       sync.Mutex
	pending  []dto.IngestCardRequest
	outcomes map[string]string
	sets     map[uuid.UUID]bool
}

func (d *cardDiscovery) Save(_ context.Context, req dto.IngestCardRequest) (dto.IngestCardResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.sets[req.Card.ExpansionSetID] = true
	d.pending = append(d.pending, req)
	return dto.IngestCardResult{State: "deferred"}, nil
}

func (d *cardDiscovery) ObserveCollector(ctx context.Context, req dto.ObserveCollectorRequest) error {
	for _, item := range req.Cards {
		item.Card.ExpansionSetID = req.ExpansionSetID
		if _, err := d.Save(ctx, item); err != nil {
			return err
		}
	}
	return nil
}

func (d *cardDiscovery) ListSources(ctx context.Context, req dto.CardSourceListRequest) ([]dto.CardSourceRecord, error) {
	req.Routine = true
	records, err := d.CardIngestionService.ListSources(ctx, req)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if req.ExpansionSetID != uuid.Nil {
		d.sets[req.ExpansionSetID] = true
	}
	for _, record := range records {
		switch record.Work {
		case "final":
			d.outcomes[record.Source+"/"+record.UpstreamID] = "skipped"
		case "review":
			d.outcomes[record.Source+"/"+record.UpstreamID] = "review"
		}
	}
	return records, nil
}

func (d *cardDiscovery) record(req dto.IngestCardRequest, result dto.IngestCardResult) {
	key := req.Observation.Source + "/" + req.Observation.UpstreamID
	d.outcomes[key] = result.Outcome
	if result.State == "held" && (entity.CardSourceRecord{Reason: result.Reason}).RoutineWork() == "review" {
		d.outcomes[key] = "review"
	}
}

func (s *cardIngestionRunService) RepairFirst(ctx context.Context) (outcomes entity.CatalogIngestionOutcomes, err error) {
	discovery := &cardDiscovery{CardIngestionService: s.identity, outcomes: map[string]string{}, sets: map[uuid.UUID]bool{}}
	defer func() {
		for _, outcome := range discovery.outcomes {
			switch outcome {
			case "created":
				outcomes.NewCards++
			case "takeover":
				outcomes.MetadataTakeovers++
			case "skipped":
				outcomes.Skipped++
			case "review":
				outcomes.PendingReview++
			}
		}
		seen := map[uuid.UUID]bool{}
		for setID := range discovery.sets {
			records, readErr := s.identity.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: setID, Routine: true})
			if readErr != nil {
				err = errors.Join(err, readErr)
				return
			}
			for _, record := range records {
				if seen[record.ID] {
					continue
				}
				seen[record.ID] = true
				if record.Work == "hosting-only" {
					outcomes.HostingOnly++
				}
				if record.ImageState == "missing" || record.ImageState == "invalid" {
					outcomes.MissingImages++
				}
			}
		}
	}()
	var failures error
	for _, source := range s.sources {
		if err := ctx.Err(); err != nil {
			return outcomes, errors.Join(failures, err)
		}
		if err := source.Discover(ctx, discovery); err != nil {
			if !apperr.IsCatalogPartial(err) {
				return outcomes, errors.Join(failures, err)
			}
			outcomes.RetryableErrors++
			failures = errors.Join(failures, err)
		}
	}
	incompleteDiscovery := failures != nil
	var creates []dto.IngestCardRequest
	for i, req := range discovery.pending {
		if err := ctx.Err(); err != nil {
			return outcomes, err
		}
		result, err := s.identity.Repair(ctx, req)
		if err != nil {
			return outcomes, err
		}
		if result.State == "deferred" || result.Reason == "comparison-image-unavailable" || result.Reason == "comparison-image-failed" {
			creates = append(creates, req)
		}
		discovery.record(req, result)
		if result.RetryableError {
			outcomes.RetryableErrors++
			failures = errors.Join(failures, &apperr.CatalogPartialError{Err: ungerr.Unknown("Comparison image failed")})
		}
		logger.Infof("[%d/%d] source %s/%s: %s", i+1, len(discovery.pending), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	// Resolve both sources before hosting so Asia wins and Collector remains a fallback.
	imageRepairs, err := s.images.Repair(ctx, dto.CatalogImagesRepair{})
	outcomes.ImageRepairs = imageRepairs.Repaired
	outcomes.MissingImages = imageRepairs.MissingLegacy
	if err != nil {
		if !apperr.IsCatalogPartial(err) {
			return outcomes, errors.Join(failures, err)
		}
		outcomes.RetryableErrors++
	}
	failures = errors.Join(failures, err)
	// Keep successful observations and repairs, but incomplete discovery cannot authorize creates.
	if incompleteDiscovery {
		return outcomes, failures
	}
	var created []entity.Card
	for i, req := range creates {
		if err := ctx.Err(); err != nil {
			return outcomes, err
		}
		// Save repeats identity and Admin checks under the set lock, not a saved assessment.
		result, err := s.identity.Save(ctx, req)
		if err != nil {
			return outcomes, err
		}
		discovery.record(req, result)
		if result.RetryableError {
			outcomes.RetryableErrors++
			failures = errors.Join(failures, &apperr.CatalogPartialError{Err: ungerr.Unknown("Comparison image failed")})
		}
		if result.Outcome == "created" {
			created = append(created, result.Card)
		}
		logger.Infof("[%d/%d] deferred source %s/%s: %s", i+1, len(creates), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	if len(created) > 0 {
		repaired, repairErr := s.images.Repair(ctx, dto.CatalogImagesRepair{Cards: created})
		outcomes.ImageRepairs += repaired.Repaired
		outcomes.MissingImages += repaired.MissingLegacy
		if repairErr != nil {
			if !apperr.IsCatalogPartial(repairErr) {
				return outcomes, errors.Join(failures, repairErr)
			}
			outcomes.RetryableErrors++
		}
		failures = errors.Join(failures, repairErr)
	}
	return outcomes, failures
}
