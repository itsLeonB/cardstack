package dto

import (
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

type CatalogRunLookup struct {
	ID      uuid.UUID
	Attempt int
}

type CatalogWorkerStatus struct {
	Status string `json:"status"`
}

type CatalogAttemptLookup struct {
	RunID  uuid.UUID
	Number int
}

// CatalogRunDispatch stays between the API and worker; it is not a public run field.
type CatalogRunDispatch struct {
	ID         uuid.UUID
	DispatchID uuid.UUID
}

type CatalogRun struct {
	AttemptNumber int                             `json:"attemptNumber"`
	Attempt       *CatalogAttempt                 `json:"attempt"`
	Outcomes      entity.CatalogIngestionOutcomes `json:"outcomes"`
	ID            uuid.UUID                       `json:"id"`
	State         string                          `json:"state"`
	Step          string                          `json:"step"`
	Error         string                          `json:"error"`
	CreatedAt     time.Time                       `json:"createdAt"`
	UpdatedAt     time.Time                       `json:"updatedAt"`
}

type CatalogRunAdmission struct {
	Admitted bool       `json:"admitted"`
	Run      CatalogRun `json:"run"`
}

type CatalogRunSummary struct {
	ID           uuid.UUID `json:"id"`
	State        string    `json:"state"`
	CreatedAt    time.Time `json:"createdAt"`
	AttemptCount int       `json:"attemptCount"`
}

type CatalogRunView struct {
	Runs        []CatalogRunSummary     `json:"runs,omitempty" nullable:"false"`
	Attempts    []CatalogAttemptSummary `json:"attempts,omitempty" nullable:"false"`
	ReportError string                  `json:"reportError,omitempty"`
	Active      *CatalogRun             `json:"active"`
	Selected    *CatalogRun             `json:"selected"`
}

type CatalogAttemptSummary struct {
	Number    int       `json:"number"`
	Status    string    `json:"status"`
	StartedAt time.Time `json:"startedAt"`
	Complete  bool      `json:"complete"`
}

// CatalogAttempt contains only safe evidence recorded during this execution.
type CatalogAttempt struct {
	HeartbeatAt *time.Time                 `json:"heartbeatAt,omitempty"`
	ID          uuid.UUID                  `json:"id"`
	Number      int                        `json:"number"`
	Version     int                        `json:"version"`
	Complete    bool                       `json:"complete"`
	Status      string                     `json:"status"`
	StartedAt   time.Time                  `json:"startedAt"`
	UpdatedAt   time.Time                  `json:"updatedAt"`
	FinishedAt  *time.Time                 `json:"finishedAt"`
	Steps       []entity.CatalogStepReport `json:"steps" nullable:"false"`
}
