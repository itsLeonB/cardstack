package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type CatalogRunService interface {
	PreviewRestart(context.Context, dto.CatalogRunLookup) (dto.CatalogRestartPreview, error)
	CheckWorker(context.Context, dto.CatalogRunLookup) (dto.CatalogWorkerStatus, error)
	Start(context.Context) (dto.CatalogRunAdmission, error)
	Retry(context.Context, dto.CatalogRunLookup) (dto.CatalogRunAdmission, error)
	View(context.Context, dto.CatalogRunLookup) (dto.CatalogRunView, error)
}

type CatalogRunTrigger interface {
	Start(context.Context, dto.CatalogRunDispatch) (bool, error)
}

type catalogRunService struct {
	transactor crud.Transactor
	runs       repository.CatalogRunRepository
	trigger    CatalogRunTrigger
	model      string
}

func NewCatalogRunService(tx crud.Transactor, runs repository.CatalogRunRepository, trigger CatalogRunTrigger, model string) CatalogRunService {
	return &catalogRunService{tx, runs, trigger, model}
}

func (s *catalogRunService) Start(ctx context.Context) (dto.CatalogRunAdmission, error) {
	return s.admit(ctx, dto.CatalogRunLookup{})
}

func (s *catalogRunService) Retry(ctx context.Context, req dto.CatalogRunLookup) (dto.CatalogRunAdmission, error) {
	if req.ID == uuid.Nil {
		return dto.CatalogRunAdmission{}, ungerr.NotFoundError("Catalog run not found")
	}
	return s.admit(ctx, req)
}

func (s *catalogRunService) admit(ctx context.Context, req dto.CatalogRunLookup) (dto.CatalogRunAdmission, error) {
	restartID := req.ID
	var release func()
	if restartID != uuid.Nil {
		owned, unlock, err := s.runs.AcquireExecution(ctx)
		if err != nil {
			if app, ok := errors.AsType[ungerr.AppError](err); ok && app.HttpStatus() == http.StatusConflict {
				run, readErr := s.getRun(ctx, restartID)
				return dto.CatalogRunAdmission{Run: mapper.ToCatalogRun(run)}, readErr
			}
			return dto.CatalogRunAdmission{}, err
		}
		release = unlock
		defer release()
		ctx = owned
	}
	var run entity.CatalogRun
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		if err := s.runs.LockAdmission(ctx); err != nil {
			return err
		}
		active, err := s.runs.FindActive(ctx)
		if err != nil {
			return err
		}
		if restartID != uuid.Nil {
			if !active.IsZero() && active.ID != restartID {
				return ungerr.ConflictError("Another catalog run is active")
			}
			run, err = s.runs.FindFirst(ctx, crud.Specification[entity.CatalogRun]{Model: entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: restartID}}, ForUpdate: true})
			if err != nil {
				return err
			}
			if run.IsZero() {
				return ungerr.NotFoundError("Catalog run not found")
			}
			if run.State == "success" {
				return ungerr.ConflictError("Catalog run already finished")
			}
			preview, previewErr := s.restartPreview(ctx, run)
			if previewErr != nil {
				return previewErr
			}
			if req.PreviewToken != "" && req.PreviewToken != preview.Token {
				return ungerr.ConflictError("restart preview changed; load a new preview")
			}
			if preview.RequiresConfirmation && (!req.ConfirmUnknownAcceptance || req.PreviewToken == "") {
				return ungerr.ConflictError("confirm unknown provider acceptance in a new Restart preview before submitting")
			}
			if run.AttemptNumber == 0 && run.LegacyOutcomes == nil {
				outcomes := run.Outcomes
				run.LegacyOutcomes = &outcomes
			}
			run.ConfirmedUnknown = []uuid.UUID{}
			if preview.RequiresConfirmation {
				run.ConfirmedUnknown = preview.Work.UnknownSubmissions
			}
			// The execution lock protects the saved step; pending delivery keeps its unconsumed ticket.
			run.State, run.SafeError = "pending", ""
			if run.DispatchID == uuid.Nil {
				run.DispatchID = uuid.New()
			}
			run, err = s.runs.Update(ctx, run)
		} else if !active.IsZero() {
			run = active
		} else {
			run, err = s.runs.Insert(ctx, entity.CatalogRun{State: "pending", Step: "ingest-asia", DispatchID: uuid.New()})
		}
		return err
	})
	if release != nil {
		release()
	}
	if err != nil {
		return dto.CatalogRunAdmission{}, err
	}
	admitted := false
	// Start must never dispatch the future Restart ticket from an active execution.
	if run.State == "pending" && run.DispatchID != uuid.Nil {
		dispatch := dto.CatalogRunDispatch{ID: run.ID, DispatchID: run.DispatchID}
		dispatchCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		admitted, err = s.trigger.Start(dispatchCtx, dispatch)
		if err != nil {
			logger.Errorf("catalog run %s: worker did not confirm acceptance: %v", run.ID, err)
			saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
			defer saveCancel()
			if saveErr := s.runs.DispatchFailed(saveCtx, dispatch); saveErr != nil {
				return dto.CatalogRunAdmission{}, saveErr
			}
		}
	}
	readCtx, readCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer readCancel()
	saved, readErr := s.getRun(readCtx, run.ID)
	if readErr != nil {
		return dto.CatalogRunAdmission{Admitted: admitted, Run: mapper.ToCatalogRun(run)}, readErr
	}
	return dto.CatalogRunAdmission{Admitted: admitted, Run: mapper.ToCatalogRun(saved)}, nil
}

func (s *catalogRunService) getRun(ctx context.Context, id uuid.UUID) (entity.CatalogRun, error) {
	if id == uuid.Nil {
		return entity.CatalogRun{}, ungerr.NotFoundError("Catalog run not found")
	}
	run, err := s.runs.FindFirst(ctx, crud.Specification[entity.CatalogRun]{Model: entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: id}}})
	if err != nil {
		return entity.CatalogRun{}, err
	}
	if run.IsZero() {
		return run, ungerr.NotFoundError("Catalog run not found")
	}
	return run, nil
}

func (s *catalogRunService) View(ctx context.Context, req dto.CatalogRunLookup) (dto.CatalogRunView, error) {
	var out dto.CatalogRunView
	history, err := s.runs.FindAll(ctx, crud.Specification[entity.CatalogRun]{})
	if err != nil {
		return out, err
	}
	out.Runs = ezutil.MapSlice(history, mapper.ToCatalogRunSummary)
	active, err := s.runs.FindActive(ctx)
	if err != nil {
		return out, err
	}
	if !active.IsZero() {
		snapshot := mapper.ToCatalogRun(active)
		out.Active = &snapshot
	}
	var selected entity.CatalogRun
	if req.ID != uuid.Nil {
		selected, err = s.getRun(ctx, req.ID)
	} else {
		selected, err = s.runs.FindLatest(ctx)
	}
	if err != nil {
		return out, err
	}
	if !selected.IsZero() {
		snapshot := mapper.ToCatalogRun(selected)
		var attempt entity.CatalogAttempt
		var reportErr error
		if req.Attempt > 0 {
			attempt, reportErr = s.runs.FindRunAttempt(ctx, dto.CatalogAttemptLookup{RunID: selected.ID, Number: req.Attempt})
		} else {
			attempt, reportErr = s.runs.FindAttempt(ctx, selected.DispatchID)
		}
		if reportErr != nil {
			logger.Errorf("catalog run %s: report read failed: %v", selected.ID, reportErr)
			out.ReportError = "Could not read the attempt report. The current checkpoint is available."
		} else {
			snapshot.Attempt = mapper.ToCatalogAttempt(attempt)
		}
		out.Selected = &snapshot
		attempts, historyErr := s.runs.ListAttempts(ctx, dto.CatalogAttemptHistory{RunID: selected.ID, Before: attempt.Number})
		if historyErr != nil {
			logger.Errorf("catalog run %s: attempt history read failed: %v", selected.ID, historyErr)
			out.ReportError = "Could not read saved reports. The current checkpoint is available."
		} else {
			out.Attempts = ezutil.MapSlice(attempts, mapper.ToCatalogAttemptSummary)
			if snapshot.Attempt != nil {
				snapshot.Attempt.Recovery = mapper.ToCatalogRecovery(attempt, attempts)
			}
		}
	}
	return out, nil
}

func (s *catalogRunService) PreviewRestart(ctx context.Context, req dto.CatalogRunLookup) (dto.CatalogRestartPreview, error) {
	owned, release, err := s.runs.AcquireExecution(ctx)
	if err != nil {
		return dto.CatalogRestartPreview{}, err
	}
	defer release()
	run, err := s.getRun(owned, req.ID)
	if err != nil {
		return dto.CatalogRestartPreview{}, err
	}
	return s.restartPreview(owned, run)
}

func (s *catalogRunService) restartPreview(ctx context.Context, run entity.CatalogRun) (dto.CatalogRestartPreview, error) {
	steps := []string{entity.CatalogIngest, entity.CatalogHostImages, entity.CatalogHostAssets, entity.CatalogSubmitEmbeddings, entity.CatalogCollectEmbeddings}
	start := slices.Index(steps, run.Step)
	if run.Step == "ingest-collector" {
		start = 0
	}
	if start < 0 || run.State == "success" {
		return dto.CatalogRestartPreview{}, ungerr.ConflictError("catalog run cannot restart")
	}
	work, err := s.runs.RestartWork(ctx, s.model)
	if err != nil {
		return dto.CatalogRestartPreview{}, err
	}
	out := dto.CatalogRestartPreview{Step: run.Step, Retained: slices.Clone(steps[:start]), Repeated: slices.Clone(steps[start:]), Work: work}
	out.RequiresConfirmation = slices.Contains(out.Repeated, entity.CatalogSubmitEmbeddings) && len(work.UnknownSubmissions) > 0
	encoded, err := json.Marshal(struct {
		RunID      string
		DispatchID string
		Attempt    int
		State      string
		Preview    dto.CatalogRestartPreview
	}{run.ID.String(), run.DispatchID.String(), run.AttemptNumber, run.State, out})
	if err != nil {
		return out, ungerr.Wrap(err, "encoding Restart preview")
	}
	out.Token = fmt.Sprintf("%x", sha256.Sum256(encoded))
	return out, nil
}
