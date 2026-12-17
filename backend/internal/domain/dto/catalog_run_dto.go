package dto

import (
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

type CatalogRunLookup struct{ ID uuid.UUID }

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

type CatalogRunView struct {
	Active   *CatalogRun `json:"active"`
	Selected *CatalogRun `json:"selected"`
}

// CatalogAttempt contains only safe evidence recorded during this execution.
type CatalogAttempt struct {
	ID         uuid.UUID                  `json:"id"`
	Number     int                        `json:"number"`
	Version    int                        `json:"version"`
	Complete   bool                       `json:"complete"`
	Status     string                     `json:"status"`
	StartedAt  time.Time                  `json:"startedAt"`
	UpdatedAt  time.Time                  `json:"updatedAt"`
	FinishedAt *time.Time                 `json:"finishedAt"`
	Steps      []entity.CatalogStepReport `json:"steps" nullable:"false"`
}
