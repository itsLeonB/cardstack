package service

import (
	"context"
	"sync"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
)

// CardDiscoverySource shares one source pass with repair and creation.
type CardDiscoverySource interface {
	Discover(context.Context, CardIngestionService) error
}

type CardIngestionRun struct {
	Sources []CardDiscoverySource
	Images  *CatalogImageService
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

func (s *cardIngestionService) RepairFirst(ctx context.Context, run CardIngestionRun) error {
	discovery := &cardDiscovery{CardIngestionService: s}
	for _, source := range run.Sources {
		if err := source.Discover(ctx, discovery); err != nil {
			return err
		}
	}
	var creates []dto.IngestCardRequest
	for i, req := range discovery.pending {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := s.save(ctx, req, false)
		if err != nil {
			return err
		}
		if result.State == "deferred" {
			creates = append(creates, req)
		}
		logger.Infof("[%d/%d] source %s/%s: %s", i+1, len(discovery.pending), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	// Resolve both sources before hosting so Asia wins and Collector remains a fallback.
	if err := run.Images.Refresh(ctx); err != nil {
		return err
	}
	for i, req := range creates {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Save repeats identity and Admin checks under the set lock, not a saved assessment.
		result, err := s.Save(ctx, req)
		if err != nil {
			return err
		}
		logger.Infof("[%d/%d] deferred source %s/%s: %s", i+1, len(creates), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	return nil
}
