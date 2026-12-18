package service

import (
	"sync"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
)

// ReportCardDiscovery is optional for manual ingestion; it never controls execution.
func ReportCardDiscovery(writer CardIngestionService, event dto.CardDiscoveryEvent) {
	if reporter, ok := writer.(interface{ ReportDiscovery(dto.CardDiscoveryEvent) }); ok {
		reporter.ReportDiscovery(event)
	}
}

type ingestionSourceReports struct {
	mu         sync.Mutex
	sources    []entity.CatalogSourceReport
	records    map[string]map[string]string
	incomplete map[string]bool
	listings   map[string]int
}

func (r *ingestionSourceReports) observe(event dto.CardDiscoveryEvent) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i := range r.sources {
		source := &r.sources[i]
		if source.Source != event.Source {
			continue
		}
		switch event.Operation {
		case "fetch-source-detail":
			if !event.Failed {
				if source.FetchedDetails == nil {
					source.FetchedDetails = make(map[string]bool)
				}
				source.FetchedDetails[event.RecordID] = true
				return
			}
		case "list-expansion-sets":
			if !event.Failed && !r.incomplete[event.Source] {
				source.ExpansionSets = &event.Count
				if event.Count == 0 {
					zero := 0
					source.ListingSize = &zero
				}
			}
		case "list-source-records":
			if !event.Failed {
				r.listings[event.Source]++
			}
			source.DiscoveredRecords += event.Count
			if !event.Failed && !r.incomplete[event.Source] {
				total := event.Count
				if source.ListingSize != nil {
					total += *source.ListingSize
				}
				source.ListingSize = &total
			}
		}
		if event.Failed {
			reason := "Source record processing failed. Completed writes were kept."
			switch event.Operation {
			case "list-expansion-sets", "list-source-records":
				reason = "Source listing failed. Its total size is unknown; incomplete discovery blocks new Cards."
				r.incomplete[event.Source] = true
				source.ListingSize = nil
			case "fetch-source-detail":
				reason = "Source detail could not be read. Completed observations and repairs were kept."
			}
			failure := mapper.ToCatalogSourceFailure(event.Operation, reason, event.RecordID, event.Cause)
			found := false
			for _, prior := range source.Failures {
				if prior == failure {
					found = true
					break
				}
			}
			if !found {
				source.Failures = append(source.Failures, failure)
			}
		}
		if event.RecordID != "" {
			if r.records[event.Source] == nil {
				r.records[event.Source] = map[string]string{}
			}
			outcome := event.Outcome
			if event.Failed && outcome != "review" && outcome != "skipped" {
				outcome = "failed"
			}
			r.records[event.Source][event.RecordID] = outcome
		}
		return
	}
}

func (r *ingestionSourceReports) finish() {
	for i := range r.sources {
		source := &r.sources[i]
		if source.ExpansionSets == nil || r.listings[source.Source] != *source.ExpansionSets {
			source.ListingSize = nil
		}
		if source.ListingSize == nil && source.BlockedReason != "" {
			source.BlockedCreations = nil
		}
		for _, outcome := range r.records[source.Source] {
			switch outcome {
			case "failed":
				source.Failed++
			case "", "deferred":
				continue
			default:
				source.Processed++
				switch outcome {
				case "skipped":
					source.Unchanged++
				case "review":
					source.PendingReview++
				case "created":
					source.NewCards++
				case "takeover":
					source.MetadataChanges++
					source.MetadataTakeovers++
				}
			}
		}
		if source.Status == "completed" && source.PendingReview > 0 {
			source.Status = "completed-with-warnings"
		}
	}
}
