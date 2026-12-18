package repository

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"

	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"github.com/jackc/pgx/v5/stdlib"
	"gorm.io/gorm"
)

type CatalogRunRepository interface {
	crud.Repository[entity.CatalogRun]
	RestartWork(context.Context, string) (dto.CatalogRestartWork, error)
	LockAdmission(context.Context) error
	WithManualHosting(context.Context, func(context.Context) error) error
	AcquireExecution(context.Context) (context.Context, func(), error)
	FindActive(context.Context) (entity.CatalogRun, error)
	FindLatest(context.Context) (entity.CatalogRun, error)
	DispatchFailed(context.Context, dto.CatalogRunDispatch) error
	SaveCheckpoint(context.Context, entity.CatalogRun) error
	FindAttempt(context.Context, uuid.UUID) (entity.CatalogAttempt, error)
	FindRunAttempt(context.Context, dto.CatalogAttemptLookup) (entity.CatalogAttempt, error)
	ListAttempts(context.Context, dto.CatalogAttemptHistory) ([]entity.CatalogAttempt, error)
	SaveAttempt(context.Context, entity.CatalogAttempt) error
	Heartbeat(context.Context, uuid.UUID) error
	AcceptDispatch(context.Context, entity.CatalogRun) (entity.CatalogRun, error)
}

type catalogRunRepository struct {
	crud.Repository[entity.CatalogRun]
}
type catalogExecutionKey struct{}

func NewCatalogRunRepository(base crud.Repository[entity.CatalogRun]) CatalogRunRepository {
	return &catalogRunRepository{base}
}

// Admission is short; the separate session lock protects actual command execution.
func (r *catalogRunRepository) LockAdmission(ctx context.Context) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	if err := db.Exec("SELECT pg_advisory_xact_lock(78203024)").Error; err != nil {
		return ungerr.Wrap(err, "locking catalog admission")
	}
	return nil
}

// AcquireExecution holds one session lock, without polling or a long transaction.
func (r *catalogRunRepository) AcquireExecution(ctx context.Context) (context.Context, func(), error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, nil, err
	}
	pool, err := db.DB()
	if err != nil {
		return nil, nil, ungerr.Wrap(err, "getting catalog database")
	}
	admission, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	conn, err := pool.Conn(admission)
	if err != nil {
		return nil, nil, ungerr.Wrap(err, "getting catalog execution connection")
	}
	closeConn := func() {
		if err := conn.Close(); err != nil && !errors.Is(err, sql.ErrConnDone) {
			logger.Errorf("closing catalog execution connection: %v", err)
		}
	}
	var locked bool
	if err := conn.QueryRowContext(admission, "SELECT pg_try_advisory_lock(78203021)").Scan(&locked); err != nil {
		closeConn()
		return nil, nil, ungerr.Wrap(err, "locking catalog execution")
	}
	if !locked {
		closeConn()
		return nil, nil, ungerr.ConflictError("A catalog command is already running")
	}
	owned, cancelOwned := context.WithCancel(ctx)
	watch, stopWatch := context.WithCancel(owned)
	ready, done := make(chan error, 1), make(chan struct{})
	// Raw owns the reserved driver connection until the blocking read ends; no SQL or LISTEN is needed.
	go func() {
		defer close(done)
		started := false
		err := conn.Raw(func(raw any) error {
			started = true
			pg, ok := raw.(*stdlib.Conn)
			if !ok {
				ready <- ungerr.Unknown("Catalog execution requires the pgx session driver")
				cancelOwned()
				return driver.ErrBadConn
			}
			ready <- nil
			for {
				_, err := pg.Conn().WaitForNotification(watch)
				if err == nil {
					continue
				}
				if watch.Err() != nil {
					return nil
				}
				logger.Errorf("catalog execution session lost: %v", err)
				cancelOwned()
				return driver.ErrBadConn
			}
		})
		if !started {
			ready <- ungerr.Wrap(err, "starting catalog session watcher")
		}
		if err != nil && !errors.Is(err, driver.ErrBadConn) {
			logger.Errorf("watching catalog execution session: %v", err)
			cancelOwned()
		}
	}()
	var once sync.Once
	release := func() {
		once.Do(func() {
			stopWatch()
			<-done
			cancelOwned()
			releaseCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := conn.ExecContext(releaseCtx, "SELECT pg_advisory_unlock(78203021)"); err != nil && !errors.Is(err, sql.ErrConnDone) {
				logger.Errorf("unlocking catalog execution: %v", err)
				if err := conn.Raw(func(any) error { return driver.ErrBadConn }); err != nil && !errors.Is(err, driver.ErrBadConn) && !errors.Is(err, sql.ErrConnDone) {
					logger.Errorf("discarding catalog connection: %v", err)
				}
			}
			closeConn()
		})
	}
	if err := <-ready; err != nil {
		release()
		return nil, nil, err
	}
	return context.WithValue(owned, catalogExecutionKey{}, true), release, nil
}

func (r *catalogRunRepository) WithManualHosting(ctx context.Context, host func(context.Context) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if owned, _ := ctx.Value(catalogExecutionKey{}).(bool); !owned {
		ownedCtx, release, err := r.AcquireExecution(ctx)
		if err != nil {
			return err
		}
		defer release()
		ctx = ownedCtx
		active, err := r.FindActive(ctx)
		if err != nil {
			return err
		}
		if !active.IsZero() {
			return ungerr.ConflictError("Restart the saved catalog run before running a manual command")
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := host(ctx); err != nil {
		return err
	}
	return ctx.Err()
}

func (r *catalogRunRepository) FindActive(ctx context.Context) (entity.CatalogRun, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return entity.CatalogRun{}, err
	}
	var run entity.CatalogRun
	if err := db.Where("state IN ?", []string{"pending", "active"}).Find(&run).Error; err != nil {
		return run, ungerr.Wrap(err, "reading active catalog run")
	}
	return run, nil
}

func (r *catalogRunRepository) FindLatest(ctx context.Context) (entity.CatalogRun, error) {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return entity.CatalogRun{}, err
	}
	var run entity.CatalogRun
	if err := db.Order("created_at DESC").Limit(1).Find(&run).Error; err != nil {
		return run, ungerr.Wrap(err, "reading latest catalog run")
	}
	return run, nil
}

// A lost acknowledgement must not overwrite the state of accepted work.
func (r *catalogRunRepository) DispatchFailed(ctx context.Context, dispatch dto.CatalogRunDispatch) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	if err := db.Model(&entity.CatalogRun{}).Where("id = ? AND dispatch_id = ? AND state = 'pending'", dispatch.ID, dispatch.DispatchID).Updates(map[string]any{"safe_error": "Worker could not confirm acceptance. Use Restart; accepted work will not run twice.", "updated_at": time.Now()}).Error; err != nil {
		return ungerr.Wrap(err, "saving catalog trigger failure")
	}
	return nil
}

// AcceptDispatch consumes the exact pending ticket atomically, even if its session fails during admission.
func (r *catalogRunRepository) AcceptDispatch(ctx context.Context, expected entity.CatalogRun) (entity.CatalogRun, error) {
	var accepted entity.CatalogRun
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return accepted, err
	}
	err = crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		run, err := r.FindFirst(ctx, crud.Specification[entity.CatalogRun]{Model: entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: expected.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if run.IsZero() || run.State != "pending" || run.DispatchID == uuid.Nil || run.DispatchID != expected.DispatchID || run.Step != expected.Step {
			return ungerr.ConflictError("Catalog dispatch was already consumed or replaced")
		}
		run.DispatchID = uuid.New()
		run.AttemptNumber++
		run.State, run.SafeError = "active", ""
		accepted, err = r.Update(ctx, run)
		return err
	})
	return accepted, err
}

// SaveCheckpoint fences writes from an execution whose session was lost and replaced.
func (r *catalogRunRepository) SaveCheckpoint(ctx context.Context, run entity.CatalogRun) error {
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	return crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		saved, err := r.FindFirst(ctx, crud.Specification[entity.CatalogRun]{Model: entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: run.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if saved.IsZero() || saved.DispatchID != run.DispatchID || saved.State != "active" {
			return ungerr.ConflictError("Catalog execution no longer owns this checkpoint")
		}
		_, err = r.Update(ctx, run)
		return err
	})
}

func (r *catalogRunRepository) FindAttempt(ctx context.Context, id uuid.UUID) (entity.CatalogAttempt, error) {
	if id == uuid.Nil {
		return entity.CatalogAttempt{}, nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return entity.CatalogAttempt{}, err
	}
	return crud.NewRepository[entity.CatalogAttempt](db).FindFirst(ctx, crud.Specification[entity.CatalogAttempt]{Model: entity.CatalogAttempt{BaseEntity: crud.BaseEntity{ID: id}}})
}

func (r *catalogRunRepository) FindRunAttempt(ctx context.Context, req dto.CatalogAttemptLookup) (entity.CatalogAttempt, error) {
	if req.RunID == uuid.Nil || req.Number <= 0 {
		return entity.CatalogAttempt{}, nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return entity.CatalogAttempt{}, err
	}
	return crud.NewRepository[entity.CatalogAttempt](db).FindFirst(ctx, crud.Specification[entity.CatalogAttempt]{Model: entity.CatalogAttempt{RunID: req.RunID, Number: req.Number}})
}

func (r *catalogRunRepository) ListAttempts(ctx context.Context, req dto.CatalogAttemptHistory) ([]entity.CatalogAttempt, error) {
	if req.RunID == uuid.Nil {
		return nil, nil
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return nil, err
	}
	var attempts []entity.CatalogAttempt
	if err := db.Select("number, status, started_at, complete, CASE WHEN number < ? THEN steps ELSE NULL END AS steps", req.Before).Where("run_id = ?", req.RunID).Order("number DESC").Find(&attempts).Error; err != nil {
		return nil, ungerr.Wrap(err, "reading catalog attempt history")
	}
	return attempts, nil
}

func (r *catalogRunRepository) SaveAttempt(ctx context.Context, attempt entity.CatalogAttempt) error {
	if attempt.ID == uuid.Nil || attempt.RunID == uuid.Nil {
		return ungerr.ConflictError("Catalog attempt has no execution owner")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return err
	}
	return crud.NewTransactor(db).WithinTransaction(ctx, func(ctx context.Context) error {
		run, err := r.FindFirst(ctx, crud.Specification[entity.CatalogRun]{Model: entity.CatalogRun{BaseEntity: crud.BaseEntity{ID: attempt.RunID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if run.IsZero() || run.DispatchID != attempt.ID || run.AttemptNumber != attempt.Number || run.State == "pending" {
			return ungerr.ConflictError("Catalog execution no longer owns this report")
		}
		reports := crud.NewRepository[entity.CatalogAttempt](db)
		saved, err := reports.FindFirst(ctx, crud.Specification[entity.CatalogAttempt]{Model: entity.CatalogAttempt{BaseEntity: crud.BaseEntity{ID: attempt.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if saved.IsZero() {
			_, err = reports.Insert(ctx, attempt)
			return err
		}
		if saved.RunID != attempt.RunID || saved.Complete {
			return ungerr.ConflictError("Catalog attempt report belongs to another run or is final")
		}
		attempt.CreatedAt = saved.CreatedAt
		attempt.HeartbeatAt = saved.HeartbeatAt
		_, err = reports.Update(ctx, attempt)
		return err
	})
}

func (r *catalogRunRepository) RestartWork(ctx context.Context, model string) (dto.CatalogRestartWork, error) {
	out := dto.CatalogRestartWork{SourceRecords: map[string]int64{}, KnownJobs: []string{}, UnknownSubmissions: []uuid.UUID{}}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return out, err
	}
	var records []entity.CardSourceRecord
	if err := db.Select("source", "card_id", "expansion_set_id", "accepted_expansion_set_id", "number", "accepted_number", "reason", "comparison_failed", "image_state", "validated_image_version", "hosted_image_version", "hosted_image_key").Preload("Card", func(db *gorm.DB) *gorm.DB {
		return db.Select("id", "expansion_set_id")
	}).Find(&records).Error; err != nil {
		return out, ungerr.Wrap(err, "reading Restart source work")
	}
	for _, record := range records {
		out.SourceRecords[record.RoutineWork()]++
	}
	cards, err := NewCardRepository(crud.NewRepository[entity.Card](db)).ListImageIDs(ctx)
	if err != nil {
		return out, err
	}
	out.ImageCards = int64(len(cards))
	var batches []entity.EmbeddingBatch
	if err := db.Where("state IN ?", []string{"submitted", "uncertain"}).Order("id").Find(&batches).Error; err != nil {
		return out, ungerr.Wrap(err, "reading Restart provider jobs")
	}
	for _, batch := range batches {
		if batch.JobName != "" {
			out.KnownJobs = append(out.KnownJobs, batch.JobName)
		} else if batch.State == "uncertain" {
			out.UnknownSubmissions = append(out.UnknownSubmissions, batch.ID)
		}
	}
	embeddings := NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](db))
	states, err := embeddings.CountEmbeddingStates(WithCatalogSubmissionConsent(ctx, out.UnknownSubmissions), model, "catalog", "")
	if err != nil {
		return out, err
	}
	out.EligibleEmbeddings = states.Eligible
	slices.Sort(out.KnownJobs)
	return out, nil
}

type catalogSubmissionConsentKey struct{}

func WithCatalogSubmissionConsent(ctx context.Context, ids []uuid.UUID) context.Context {
	return context.WithValue(ctx, catalogSubmissionConsentKey{}, ids)
}
