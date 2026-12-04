package service

import (
	"context"
	"errors"
	"sync"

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
}

func (d *cardDiscovery) Save(_ context.Context, req dto.IngestCardRequest) (dto.IngestCardResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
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
	records, err := d.CardIngestionService.ListSources(ctx, req)
	if err != nil {
		return nil, err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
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
	discovery := &cardDiscovery{CardIngestionService: s.identity, outcomes: map[string]string{}}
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
	}()
	var failures error
	for _, source := range s.sources {
		if err := ctx.Err(); err != nil {
			return outcomes, errors.Join(failures, err)
		}
		failures = errors.Join(failures, source.Discover(ctx, discovery))
	}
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
		logger.Infof("[%d/%d] source %s/%s: %s", i+1, len(discovery.pending), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	// Resolve both sources before hosting so Asia wins and Collector remains a fallback.
	outcomes.ImageRepairs, err = s.images.Repair(ctx)
	failures = errors.Join(failures, err)
	// Keep successful observations and repairs, but incomplete discovery cannot authorize creates.
	if failures != nil {
		return outcomes, failures
	}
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
		logger.Infof("[%d/%d] deferred source %s/%s: %s", i+1, len(creates), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	return outcomes, nil
}
