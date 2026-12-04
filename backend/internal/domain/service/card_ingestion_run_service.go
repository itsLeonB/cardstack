package service

import (
	"context"
	"errors"
	"sync"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
)

// CardDiscoverySource shares one source pass with repair and creation.
type CardDiscoverySource interface {
	Discover(context.Context, CardIngestionService) error
}

type CardIngestionRunService interface {
	RepairFirst(context.Context) error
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
	mu      sync.Mutex
	pending []dto.IngestCardRequest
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

func (s *cardIngestionRunService) RepairFirst(ctx context.Context) error {
	discovery := &cardDiscovery{CardIngestionService: s.identity}
	var failures error
	for _, source := range s.sources {
		if err := ctx.Err(); err != nil {
			return errors.Join(failures, err)
		}
		failures = errors.Join(failures, source.Discover(ctx, discovery))
	}
	var creates []dto.IngestCardRequest
	for i, req := range discovery.pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := s.identity.Repair(ctx, req)
		if err != nil {
			return err
		}
		if result.State == "deferred" || result.Reason == "comparison-image-unavailable" || result.Reason == "comparison-image-failed" {
			creates = append(creates, req)
		}
		logger.Infof("[%d/%d] source %s/%s: %s", i+1, len(discovery.pending), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	// Resolve both sources before hosting so Asia wins and Collector remains a fallback.
	failures = errors.Join(failures, s.images.Refresh(ctx))
	// Keep successful observations and repairs, but incomplete discovery cannot authorize creates.
	if failures != nil {
		return failures
	}
	for i, req := range creates {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Save repeats identity and Admin checks under the set lock, not a saved assessment.
		result, err := s.identity.Save(ctx, req)
		if err != nil {
			return err
		}
		logger.Infof("[%d/%d] deferred source %s/%s: %s", i+1, len(creates), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	return nil
}
