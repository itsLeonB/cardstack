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
	return &dto.CatalogAttempt{HeartbeatAt: attempt.HeartbeatAt, ID: attempt.ID, Number: attempt.Number, Version: attempt.Version, Complete: attempt.Complete, Status: attempt.Status, StartedAt: attempt.StartedAt, UpdatedAt: attempt.UpdatedAt, FinishedAt: attempt.FinishedAt, Steps: attempt.Steps}
}

func ToCatalogAttemptSummary(attempt entity.CatalogAttempt) dto.CatalogAttemptSummary {
	return dto.CatalogAttemptSummary{Number: attempt.Number, Status: attempt.Status, StartedAt: attempt.StartedAt, Complete: attempt.Complete}
}
