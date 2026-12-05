package catalogrunner

import (
	"context"

	"crypto/subtle"
	"net/http"
	"sync"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
)

// Step uses the same operations as the manual commands, without item-progress tables.
type Step struct {
	Name string
	// ResumeFrom accepts a saved checkpoint from before steps were combined.
	ResumeFrom string
	Run        func(context.Context) error
	Ingest     func(context.Context) (entity.CatalogIngestionOutcomes, error)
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
	failedStep := ""
	for i := start; i < len(w.steps); i++ {
		step := w.steps[i]
		if failedStep == "" {
			run.Step = step.Name
		}
		logger.Infof("catalog run %s: %s", run.ID, step.Name)
		err := ctx.Err()
		if err == nil {
			if step.Ingest != nil {
				run.Outcomes, err = step.Ingest(ctx)
			} else {
				err = step.Run(ctx)
			}
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			if step.Ingest == nil && apperr.IsCatalogPartial(err) {
				run.Outcomes.RetryableErrors++
			}
			logger.Errorf("catalog run %s failed at %s: %v", run.ID, step.Name, err)
			if failedStep == "" {
				failedStep = step.Name
			}
			run.Step = failedStep
			if run.SafeError != "" {
				run.SafeError += " "
			}
			if step.Name == "submit-embeddings" {
				run.SafeError += "Embedding submission failed; acceptance may be unknown. Manual Restart may create another billable job. Known jobs will be reused."
			} else if apperr.IsCatalogPartial(err) {
				run.SafeError += "Partial failure: completed writes were kept; independent work continued. Restart reselects unfinished work."
			} else {
				run.SafeError += "Step failed or stopped. Check worker logs, then Restart this step."
			}
			if ctx.Err() != nil || !apperr.IsCatalogPartial(err) {
				run.State = "failed"
				w.save(ctx, run)
				return
			}
		} else {
			if failedStep == "" && i+1 < len(w.steps) {
				run.Step = w.steps[i+1].Name
			}
		}
		if !w.save(ctx, run) {
			return
		}
	}
	run.State = "success"
	if failedStep != "" {
		run.State, run.Step = "failed", failedStep
	}
	w.save(ctx, run)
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

// Wait runs after HTTP shutdown, so admission cannot race WaitGroup.Wait.
func (w *Worker) Wait() { w.wg.Wait() }
