package service

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/google/uuid"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"

	"github.com/itsLeonB/ezutil/v2"
	"github.com/itsLeonB/ungerr"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
)

// CardDiscoverySource shares one source pass with repair and creation.
type CardDiscoverySource struct {
	Source   string
	Discover func(context.Context, CardIngestionService) error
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
	changes  map[uuid.UUID]string
	outcomes map[string]string
	reports  *ingestionSourceReports
}

func (d *cardDiscovery) ReportDiscovery(event dto.CardDiscoveryEvent) { d.reports.observe(event) }

func (d *cardDiscovery) Save(ctx context.Context, req dto.IngestCardRequest) (dto.IngestCardResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.pending = append(d.pending, req)
	catalogprogress.Record(ctx, "Discover source records", int64(len(d.pending)), nil, "source records")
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
	if (result.Outcome == "created" || result.Outcome == "takeover") && d.changes[result.Card.ID] != "created" {
		d.changes[result.Card.ID] = result.Outcome
	}
	d.outcomes[key] = result.Outcome
	if result.State == "held" && (entity.CardSourceRecord{Reason: result.Reason}).RoutineWork() == "review" {
		d.outcomes[key] = "review"
	}
	outcome := d.outcomes[key]
	if result.RetryableError && outcome != "review" && outcome != "skipped" {
		outcome = "failed"
	}
	d.ReportDiscovery(dto.CardDiscoveryEvent{Source: req.Observation.Source, RecordID: req.Observation.UpstreamID, Outcome: outcome})
}

func (s *cardIngestionRunService) RepairFirst(ctx context.Context) (outcomes entity.CatalogIngestionOutcomes, err error) {
	outcomes.Version = 1
	if len(s.sources) > 0 {
		outcomes.Sources = ezutil.MapSlice(s.sources, func(source CardDiscoverySource) entity.CatalogSourceReport {
			return entity.CatalogSourceReport{Source: source.Source, Status: "not-started", Version: 1}
		})
	}
	recordFailure := func(source, operation, reason, recordID string, cause error) {
		for i := range outcomes.Sources {
			if outcomes.Sources[i].Source == source {
				outcomes.Sources[i].Status = "partially-failed"
				failure := mapper.ToCatalogSourceFailure(operation, reason, recordID, cause)
				if !slices.Contains(outcomes.Sources[i].Failures, failure) {
					outcomes.Sources[i].Failures = append(outcomes.Sources[i].Failures, failure)
				}
				return
			}
		}
	}
	sourceCountsAvailable := false
	outcomes.SourceCountsAvailable = &sourceCountsAvailable
	reports := &ingestionSourceReports{sources: outcomes.Sources, records: map[string]map[string]string{}, incomplete: map[string]bool{}, listings: map[string]int{}}
	defer reports.finish()
	discovery := &cardDiscovery{CardIngestionService: s.identity, changes: map[uuid.UUID]string{}, outcomes: map[string]string{}, reports: reports}
	finished := make(map[int]bool)
	defer func() {
		unfinished := make(map[string]bool)
		for i, req := range discovery.pending {
			if !finished[i] {
				unfinished[req.Observation.Source] = true
			}
		}
		for i := range outcomes.Sources {
			source := &outcomes.Sources[i]
			if source.Status != "running" {
				continue
			}
			source.Status = "completed"
			if unfinished[source.Source] {
				source.Status = "blocked"
				if ctx.Err() != nil {
					source.Status = "interrupted"
				}
			}
		}
	}()
	defer func() {
		for _, outcome := range discovery.changes {
			switch outcome {
			case "created":
				outcomes.NewCards++
			case "takeover":
				outcomes.MetadataTakeovers++
			}
		}
		for _, outcome := range discovery.outcomes {
			switch outcome {
			case "skipped":
				outcomes.Skipped++
			case "review":
				outcomes.PendingReview++
			}
		}
		records, readErr := s.identity.ListSources(ctx, dto.CardSourceListRequest{Routine: true})
		if readErr != nil {
			err = errors.Join(err, &mapper.CatalogOperationError{Operation: "list-source-records", Err: readErr})
		} else {
			sourceCountsAvailable = true
			outcomes.PendingReview = 0
			for _, record := range records {
				if record.Work == "review" {
					outcomes.PendingReview++
				}
				if record.Work == "hosting-only" {
					outcomes.HostingOnly++
				}
				switch record.ImageState {
				case "missing":
					outcomes.MissingSourceImages++
				case "invalid":
					outcomes.InvalidSourceImages++
				}
			}
		}
		missing, countErr := s.images.CountWithoutHostedImage(ctx)
		if countErr != nil {
			err = errors.Join(err, &mapper.CatalogOperationError{Operation: "count-unhosted-cards", Err: countErr})
			return
		}
		outcomes.CardsWithoutHostedImage = &missing
	}()
	var failures error
	for i, source := range s.sources {
		if err := ctx.Err(); err != nil {
			return outcomes, errors.Join(failures, err)
		}
		outcomes.Sources[i].Status = "running"
		catalogprogress.Record(ctx, "Discover "+source.Source, 0, nil, "source records")
		if err := source.Discover(ctx, discovery); err != nil {
			if !apperr.IsCatalogPartial(err) || len(outcomes.Sources[i].Failures) == 0 {
				recordFailure(source.Source, "discover-source", "Source discovery failed. Completed observations were kept; incomplete discovery blocks new Cards.", "", err)
			} else {
				outcomes.Sources[i].Status = "partially-failed"
			}

			if !apperr.IsCatalogPartial(err) {
				outcomes.Sources[i].Status = "failed"
				return outcomes, errors.Join(failures, err)
			}
			outcomes.RetryableErrors++
			failures = errors.Join(failures, err)
		}
	}
	incompleteDiscovery := failures != nil
	var creates []int
	deferredCreations := map[int]bool{}
	catalogprogress.Record(ctx, "Repair source records", 0, new(int64(len(discovery.pending))), "source records")
	for i, req := range discovery.pending {
		if err := ctx.Err(); err != nil {
			return outcomes, errors.Join(failures, err)
		}
		result, err := s.identity.Repair(ctx, req)
		if err != nil {
			discovery.ReportDiscovery(dto.CardDiscoveryEvent{Source: req.Observation.Source, RecordID: req.Observation.UpstreamID, Outcome: "failed", Operation: "repair-source-record"})
			recordFailure(req.Observation.Source, "repair-source-record", "Source record repair failed. Completed writes were kept.", req.Observation.UpstreamID, err)

			return outcomes, errors.Join(failures, err)
		}
		deferredCreations[i] = result.State == "deferred"
		if result.State == "deferred" || result.Reason == "comparison-image-unavailable" || result.Reason == "comparison-image-failed" {
			creates = append(creates, i)
		} else {
			finished[i] = true
		}
		discovery.record(req, result)
		if result.RetryableError {
			recordFailure(req.Observation.Source, "compare-source-image", "Source image comparison failed. Saved catalog data and review decisions were kept.", req.Observation.UpstreamID, nil)
			outcomes.RetryableErrors++
			failures = errors.Join(failures, &apperr.CatalogPartialError{Err: ungerr.Unknown("Comparison image failed")})
		}
		catalogprogress.Record(ctx, "Repair source records", int64(i+1), new(int64(len(discovery.pending))), "source records")
		logger.Infof("[%d/%d] source %s/%s: %s", i+1, len(discovery.pending), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	for i := range outcomes.Sources {
		outcomes.Sources[i].BlockedCreations = new(0)
	}
	// Keep successful observations and repairs, but incomplete discovery cannot authorize creates.
	if incompleteDiscovery {
		for i := range outcomes.Sources {
			source := &outcomes.Sources[i]
			source.BlockedReason = "Incomplete Source discovery blocks new Cards. Completed repairs and matches were kept."
			if source.ListingSize == nil || source.ExpansionSets == nil || reports.listings[source.Source] != *source.ExpansionSets {
				source.BlockedCreations = nil
			}
		}
		for _, index := range creates {
			req := discovery.pending[index]
			for i := range outcomes.Sources {
				source := &outcomes.Sources[i]
				if source.Source != req.Observation.Source {
					continue
				}
				if !deferredCreations[index] {
					source.BlockedCreations = nil
				} else if source.BlockedCreations != nil {
					(*source.BlockedCreations)++
				}
			}
		}
	}
	// Resolve both sources before hosting so Asia wins and Collector remains a fallback.
	imageRepairs, err := s.images.Repair(ctx, dto.CatalogImagesRepair{})
	outcomes.ImageRepairs = imageRepairs.Repaired
	if err != nil {
		failures = errors.Join(failures, &mapper.CatalogOperationError{Operation: "repair-card-images", Err: err})
		if !apperr.IsCatalogPartial(err) {
			return outcomes, failures
		}
		outcomes.RetryableErrors++
	}
	if incompleteDiscovery {
		return outcomes, failures
	}
	var created []entity.Card
	catalogprogress.Record(ctx, "Process deferred source records", 0, new(int64(len(creates))), "source records")
	for i, pendingIndex := range creates {
		req := discovery.pending[pendingIndex]
		if err := ctx.Err(); err != nil {
			return outcomes, errors.Join(failures, err)
		}
		// Save repeats identity and Admin checks under the set lock, not a saved assessment.
		result, err := s.identity.Save(ctx, req)
		if err != nil {
			discovery.ReportDiscovery(dto.CardDiscoveryEvent{Source: req.Observation.Source, RecordID: req.Observation.UpstreamID, Outcome: "failed", Operation: "save-source-record"})
			recordFailure(req.Observation.Source, "save-source-record", "Source record processing failed. Completed writes were kept.", req.Observation.UpstreamID, err)

			return outcomes, errors.Join(failures, err)
		}
		finished[pendingIndex] = true
		discovery.record(req, result)
		if result.RetryableError {
			recordFailure(req.Observation.Source, "compare-source-image", "Source image comparison failed. Saved catalog data and review decisions were kept.", req.Observation.UpstreamID, nil)
			outcomes.RetryableErrors++
			failures = errors.Join(failures, &apperr.CatalogPartialError{Err: ungerr.Unknown("Comparison image failed")})
		}
		if result.Outcome == "created" {
			created = append(created, result.Card)
		}
		catalogprogress.Record(ctx, "Process deferred source records", int64(i+1), new(int64(len(creates))), "source records")
		logger.Infof("[%d/%d] deferred source %s/%s: %s", i+1, len(creates), req.Observation.Source, req.Observation.UpstreamID, result.State)
	}
	if len(created) > 0 {
		repaired, repairErr := s.images.Repair(ctx, dto.CatalogImagesRepair{Cards: created})
		outcomes.ImageRepairs += repaired.Repaired
		if repairErr != nil {
			failures = errors.Join(failures, &mapper.CatalogOperationError{Operation: "repair-card-images", Err: repairErr})
			if !apperr.IsCatalogPartial(repairErr) {
				return outcomes, failures
			}
			outcomes.RetryableErrors++
		}
	}
	return outcomes, failures
}
