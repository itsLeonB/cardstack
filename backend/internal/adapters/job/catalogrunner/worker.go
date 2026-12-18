package catalogrunner

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

// Step uses the same operations as the manual commands, without item-progress tables.
type Step struct {
	Name string
	// ResumeFrom accepts a saved checkpoint from before steps were combined.
	ResumeFrom    string
	Run           func(context.Context) error
	RunReport     func(context.Context) ([]entity.CatalogOperationReport, error)
	RunCollection func(context.Context, func([]entity.CatalogOperationReport, bool, bool)) ([]entity.CatalogOperationReport, error)
	Ingest        func(context.Context) (entity.CatalogIngestionOutcomes, error)
}

type Worker struct {
	ctx   context.Context
	runs  repository.CatalogRunRepository
	steps []Step
	token string
	mu    sync.Mutex
	busy  bool
	wg    sync.WaitGroup
}

func NewWorker(ctx context.Context, runs repository.CatalogRunRepository, steps []Step, token string) *Worker {
	return &Worker{ctx: ctx, runs: runs, steps: steps, token: token}
}

func (w *Worker) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health", func(rw http.ResponseWriter, _ *http.Request) { rw.WriteHeader(http.StatusOK) })
	mux.HandleFunc("POST /internal/catalog-runs/{runID}/start", w.start)
	return mux
}

func (w *Worker) start(rw http.ResponseWriter, r *http.Request) {
	if w.token == "" || subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+w.token)) != 1 {
		http.Error(rw, "Unauthorized", http.StatusUnauthorized)
		return
	}
	id, err := uuid.Parse(r.PathValue("runID"))
	if err != nil || id == uuid.Nil {
		http.Error(rw, "Invalid run ID", http.StatusBadRequest)
		return
	}
	dispatchID, err := uuid.Parse(r.Header.Get("Idempotency-Key"))
	if err != nil || dispatchID == uuid.Nil {
		http.Error(rw, "Invalid dispatch ID", http.StatusBadRequest)
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy || w.ctx.Err() != nil {
		http.Error(rw, "Catalog worker is busy or stopping", http.StatusConflict)
		return
	}
	// Acceptance and the session lock use the process context, never the request lifetime.
	ctx, release, err := w.runs.AcquireExecution(w.ctx)
	if err != nil {
		logger.Errorf("catalog run %s: execution admission failed: %v", id, err)
		http.Error(rw, "Catalog execution is unavailable or busy", http.StatusConflict)
		return
	}
	admission, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	run, err := w.runs.FindFirst(admission, crud.Specification[entity.CatalogRun]{Model: entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: id}}})
	if err != nil {
		release()
		logger.Errorf("catalog run %s: reading admission failed: %v", id, err)
		http.Error(rw, "Cannot read catalog run", http.StatusServiceUnavailable)
		return
	}
	if run.IsZero() {
		release()
		http.Error(rw, "Catalog run not found", http.StatusNotFound)
		return
	}
	start := -1
	for i, step := range w.steps {
		if step.Name == run.Step || (step.ResumeFrom != "" && step.ResumeFrom == run.Step) {
			start = i
			break
		}
	}
	if run.State != "pending" || run.DispatchID != dispatchID || start < 0 {
		release()
		http.Error(rw, "Catalog run cannot restart", http.StatusConflict)
		return
	}
	run, err = w.runs.AcceptDispatch(admission, run)
	if err != nil {
		release()
		logger.Errorf("catalog run %s: saving admission failed: %v", id, err)
		http.Error(rw, "Cannot accept catalog run", http.StatusServiceUnavailable)
		return
	}
	w.busy = true
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer func() { release(); w.mu.Lock(); w.busy = false; w.mu.Unlock() }()
		w.execute(ctx, run, start)
	}()
	rw.WriteHeader(http.StatusAccepted)
}

func (w *Worker) execute(ctx context.Context, run entity.CatalogRun, start int) {
	ctx = repository.WithCatalogSubmissionConsent(ctx, run.ConfirmedUnknown)
	attempt := entity.NewCatalogAttempt(run)
	attempt.Status = "running"
	heartbeat := time.Now().UTC()
	attempt.HeartbeatAt = &heartbeat
	w.saveReport(ctx, attempt)
	stopHeartbeat := w.heartbeat(ctx, attempt.ID)
	defer func() {
		stopHeartbeat()
		now := time.Now().UTC()
		if attempt.Status == "running" || attempt.Status == "waiting-for-provider" {
			attempt.Status = "interrupted"
		}
		attempt.FinishedAt = &now
		attempt.Complete = true
		w.saveReport(ctx, attempt)
		if run.State != "active" {
			w.save(ctx, run)
		}
	}()
	failedStep := ""
	for i := start; i < len(w.steps); i++ {
		step := w.steps[i]
		reportIndex := slices.IndexFunc(attempt.Steps, func(report entity.CatalogStepReport) bool { return report.Name == step.Name })
		if reportIndex < 0 {
			attempt.Steps = append(attempt.Steps, entity.CatalogStepReport{Name: step.Name, Operation: step.Name, Unit: "operations"})
			reportIndex = len(attempt.Steps) - 1
		}
		report := &attempt.Steps[reportIndex]
		now := time.Now().UTC()
		report.Status, report.StartedAt = "running", &now
		w.saveReport(ctx, attempt)
		if failedStep == "" {
			run.Step = step.Name
		}
		logger.Infof("catalog run %s: %s", run.ID, step.Name)
		lastProgress := time.Time{}
		var progressMu sync.Mutex
		stepCtx := catalogprogress.WithReporter(ctx, func(update catalogprogress.Update) {
			progressMu.Lock()
			defer progressMu.Unlock()
			changedOperation := report.Operation != update.Operation
			report.Operation, report.Processed, report.Total, report.Unit = update.Operation, &update.Processed, update.Total, update.Unit
			if changedOperation || time.Since(lastProgress) >= time.Second || (update.Total != nil && update.Processed == *update.Total) {
				w.saveReport(ctx, attempt)
				lastProgress = time.Now()
			}
		})
		stepCtx, media := service.WithCatalogMediaReport(stepCtx, step.Name)
		err := ctx.Err()
		if err == nil {
			if step.Ingest != nil {
				run.Outcomes, err = step.Ingest(stepCtx)
				outcomes := run.Outcomes
				if attempt.Number > 1 {
					history, readErr := w.runs.ListAttempts(ctx, dto.CatalogAttemptHistory{RunID: run.ID, Before: attempt.Number})
					if readErr != nil {
						logger.Errorf("catalog run %s: cannot confirm detail rechecks: %v", run.ID, readErr)
					} else {
						mapper.RecordCatalogRechecks(outcomes.Sources, history)
					}
				}
				outcomes.ImageRepairs = 0
				report.Outcomes = &outcomes
				if run.Outcomes.ImageRepairs > 0 || err == nil || apperr.IsCatalogPartial(err) {
					imageIndex := slices.IndexFunc(attempt.Steps, func(item entity.CatalogStepReport) bool { return item.Name == entity.CatalogHostImages })
					attempt.Steps[imageIndex].Evidence = append(attempt.Steps[imageIndex].Evidence, entity.CatalogOperationReport{Name: "repair-card-images", Origin: step.Name, RecordedAt: time.Now().UTC(), Counts: []entity.CatalogReportCount{{Name: "Image repairs", Unit: "Cards", Kind: "attempt-change", Value: new(int64(run.Outcomes.ImageRepairs))}}})
				}
			} else if step.RunCollection != nil {
				report.Evidence, err = step.RunCollection(stepCtx, func(evidence []entity.CatalogOperationReport, waiting, failed bool) {
					report.Evidence = evidence
					report.Status, attempt.Status = "running", "running"
					if waiting {
						report.Status, attempt.Status = "waiting-for-provider", "waiting-for-provider"
					}
					if failed {
						report.Error = "Some collection operations failed. Successful results were kept; pending jobs are still being checked."
					}
					w.saveReport(ctx, attempt)
				})
			} else if step.RunReport != nil {
				report.Evidence, err = step.RunReport(stepCtx)
			} else {
				err = step.Run(stepCtx)
			}
		}
		for target, evidence := range media.Reports() {
			index := slices.IndexFunc(attempt.Steps, func(item entity.CatalogStepReport) bool { return item.Name == target })
			if index >= 0 {
				attempt.Steps[index].Evidence = append(attempt.Steps[index].Evidence, evidence...)
			}
		}
		if err == nil {
			err = ctx.Err()
		}
		finished := time.Now().UTC()
		report.FinishedAt = &finished
		report.Failures = mapper.ToCatalogFailureReports(*report, err)
		report.Status = "completed"
		if err == nil && report.Outcomes != nil && (report.Outcomes.PendingReview > 0 || report.Outcomes.MissingSourceImages > 0 || report.Outcomes.InvalidSourceImages > 0 || (report.Outcomes.CardsWithoutHostedImage != nil && *report.Outcomes.CardsWithoutHostedImage > 0)) {
			report.Status = "completed-with-warnings"
		}
		if err == nil && mediaWarnings(report.Evidence) {
			report.Status = "completed-with-warnings"
		}
		if err != nil {
			report.Status = "failed"
			if apperr.IsCatalogPartial(err) {
				report.Status = "partially-failed"
			}
			if ctx.Err() != nil {
				report.Status = "interrupted"
			}
			if step.Ingest == nil && apperr.IsCatalogPartial(err) {
				run.Outcomes.RetryableErrors++
			}
			logger.Errorf("catalog run %s failed at %s: %v", run.ID, step.Name, err)
			if failedStep == "" {
				failedStep = step.Name
			}
			run.Step = failedStep
			if step.Name == entity.CatalogSubmitEmbeddings {
				report.Error = submissionReportError(report.Failures)
			} else if apperr.IsCatalogPartial(err) {
				report.Error = "Partial failure: completed writes were kept; independent work continued. Restart reselects unfinished work."
			} else {
				report.Error = "Step failed or stopped. Check worker logs, then Restart this step."
			}
			if run.SafeError != "" {
				run.SafeError += " "
			}
			run.SafeError += report.Error
			if ctx.Err() != nil || !apperr.IsCatalogPartial(err) {
				run.State = "failed"
				attempt.Status = report.Status
				return
			}
		} else if failedStep == "" && i+1 < len(w.steps) {
			run.Step = w.steps[i+1].Name
		}
		if !w.save(ctx, run) {
			return
		}
		w.saveReport(ctx, attempt)
	}
	run.State, attempt.Status = "success", "completed"
	if slices.ContainsFunc(attempt.Steps, func(report entity.CatalogStepReport) bool { return report.Status == "completed-with-warnings" }) {
		attempt.Status = "completed-with-warnings"
	}
	if failedStep != "" {
		run.State, run.Step, attempt.Status = "failed", failedStep, "partially-failed"
	}
}

func (w *Worker) save(ctx context.Context, run entity.CatalogRun) bool {
	saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := w.runs.SaveCheckpoint(saveCtx, run); err != nil {
		logger.Errorf("catalog run %s: checkpoint could not be saved; manual Restart is required: %v", run.ID, err)
		return false
	}
	return true
}

// Retry evidence writes only: never repeat catalog or provider operations.
func (w *Worker) saveReport(ctx context.Context, attempt entity.CatalogAttempt) {
	for retry := range 3 {
		saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := w.runs.SaveAttempt(saveCtx, attempt)
		cancel()
		if err == nil {
			return
		}
		logger.Errorf("catalog attempt %s: report write failed: %v", attempt.ID, err)
		if app, ok := errors.AsType[ungerr.AppError](err); ok && app.HttpStatus() == http.StatusConflict {
			return
		}
		if retry < 2 {
			time.Sleep(time.Duration(retry+1) * 100 * time.Millisecond)
		}
	}
}

// Wait runs after HTTP shutdown, so admission cannot race WaitGroup.Wait.
func (w *Worker) Wait() { w.wg.Wait() }
