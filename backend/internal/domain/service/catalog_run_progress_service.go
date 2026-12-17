package service

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/ungerr"
)

// CheckWorker uses the execution lock as positive evidence; heartbeat age is not proof.
func (s *catalogRunService) CheckWorker(ctx context.Context, req dto.CatalogRunLookup) (dto.CatalogWorkerStatus, error) {
	run, err := s.getRun(ctx, req.ID)
	if err != nil {
		return dto.CatalogWorkerStatus{}, err
	}
	owned, release, err := s.runs.AcquireExecution(ctx)
	if err != nil {
		if app, ok := errors.AsType[ungerr.AppError](err); ok && app.HttpStatus() == http.StatusConflict {
			attempt, err := s.runs.FindAttempt(ctx, run.DispatchID)
			if err != nil {
				return dto.CatalogWorkerStatus{}, err
			}
			if attempt.Complete {
				return dto.CatalogWorkerStatus{Status: attempt.Status}, nil
			}
			// The global lock does not identify which attempt owns execution.
			return dto.CatalogWorkerStatus{Status: "unknown"}, nil
		}
		return dto.CatalogWorkerStatus{}, err
	}
	defer release()
	// Re-read after taking the lock: another dispatch may have finished while we waited.
	run, err = s.getRun(owned, run.ID)
	if err != nil {
		return dto.CatalogWorkerStatus{}, err
	}
	attempt, err := s.runs.FindAttempt(owned, run.DispatchID)
	if err != nil {
		return dto.CatalogWorkerStatus{}, err
	}
	if attempt.IsZero() {
		return dto.CatalogWorkerStatus{Status: "unknown"}, nil
	}
	if attempt.Complete {
		return dto.CatalogWorkerStatus{Status: attempt.Status}, nil
	}
	if run.State != "active" {
		return dto.CatalogWorkerStatus{Status: "unknown"}, nil
	}
	now := time.Now().UTC()
	attempt.Status, attempt.FinishedAt, attempt.Complete = "interrupted", &now, true
	for i := range attempt.Steps {
		step := &attempt.Steps[i]
		if step.Status == "running" || step.Status == "waiting-for-provider" {
			step.Status, step.FinishedAt = "interrupted", &now
		}
	}
	if err := s.runs.SaveAttempt(owned, attempt); err != nil {
		return dto.CatalogWorkerStatus{}, err
	}
	return dto.CatalogWorkerStatus{Status: "interrupted"}, nil
}
