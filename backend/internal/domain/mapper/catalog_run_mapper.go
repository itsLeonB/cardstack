package mapper

import (
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToCatalogRunSummary(run entity.CatalogRun) dto.CatalogRunSummary {
	return dto.CatalogRunSummary{ID: run.ID, State: run.State, CreatedAt: run.CreatedAt, AttemptCount: run.AttemptNumber}
}

func ToCatalogRun(run entity.CatalogRun) dto.CatalogRun {
	return dto.CatalogRun{LegacyOutcomes: run.LegacyOutcomes, AttemptNumber: run.AttemptNumber, ID: run.ID, State: run.State, Step: run.Step, Error: run.SafeError, Outcomes: run.Outcomes, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}
}

func ToCatalogAttempt(attempt entity.CatalogAttempt) *dto.CatalogAttempt {
	if attempt.IsZero() {
		return nil
	}
	return &dto.CatalogAttempt{Summary: catalogAttemptTotals(attempt), HeartbeatAt: attempt.HeartbeatAt, ID: attempt.ID, Number: attempt.Number, Version: attempt.Version, Complete: attempt.Complete, Status: attempt.Status, StartedAt: attempt.StartedAt, UpdatedAt: attempt.UpdatedAt, FinishedAt: attempt.FinishedAt, Steps: attempt.Steps}
}

func catalogAttemptTotals(attempt entity.CatalogAttempt) dto.CatalogAttemptTotals {
	totals := dto.CatalogAttemptTotals{StepStatuses: map[string]int{}}
	for _, step := range attempt.Steps {
		totals.StepStatuses[step.Status]++
		for _, failure := range step.Failures {
			if failure.Severity == "warning" {
				totals.WarningGroups++
			} else {
				totals.FailureGroups++
			}
		}
		totals.WarningGroups += CatalogMediaWarningGroups(step.Evidence)
		if attempt.Version < 2 {
			continue
		}
		if out := step.Outcomes; step.Name == entity.CatalogIngest && out != nil {
			totals.NewCards = &out.NewCards
			totals.UpdatedCards = &out.MetadataTakeovers
			if out.SourceCountsAvailable == nil || *out.SourceCountsAvailable {
				totals.PendingReview = &out.PendingReview
			}
		}
		if step.Name != entity.CatalogHostImages {
			continue
		}
		for _, operation := range step.Evidence {
			if operation.Name != "repair-card-images" {
				continue
			}
			for _, count := range operation.Counts {
				if count.Name == "Image repairs" && count.Kind == "attempt-change" && count.Value != nil {
					if totals.ImageRepairs == nil {
						totals.ImageRepairs = new(int64)
					}
					*totals.ImageRepairs += *count.Value
				}
			}
		}
	}
	return totals
}

func ToCatalogAttemptSummary(attempt entity.CatalogAttempt) dto.CatalogAttemptSummary {
	return dto.CatalogAttemptSummary{Number: attempt.Number, Status: attempt.Status, StartedAt: attempt.StartedAt, Complete: attempt.Complete}
}
