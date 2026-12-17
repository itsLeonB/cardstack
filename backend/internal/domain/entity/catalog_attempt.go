package entity

import (
	"time"

	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// CatalogAttempt is evidence only; checkpoints and provider jobs still own recovery.
type CatalogAttempt struct {
	crud.BaseEntity
	RunID      uuid.UUID
	Number     int
	Version    int
	Complete   bool
	Status     string
	StartedAt  time.Time
	FinishedAt *time.Time
	Steps      []CatalogStepReport `gorm:"serializer:json"`
}

type CatalogStepReport struct {
	Name          string                    `json:"name"`
	Status        string                    `json:"status" enum:"not-started,running,completed,completed-with-warnings,partially-failed,failed,blocked,interrupted,waiting-for-provider"`
	StartedAt     *time.Time                `json:"startedAt"`
	FinishedAt    *time.Time                `json:"finishedAt"`
	Operation     string                    `json:"operation"`
	Error         string                    `json:"error"`
	AffectedCount *int                      `json:"affectedCount"`
	Unit          string                    `json:"unit"`
	Outcomes      *CatalogIngestionOutcomes `json:"outcomes"`
}

func NewCatalogAttempt(run CatalogRun) CatalogAttempt {
	steps := make([]CatalogStepReport, 0, 5)
	for _, name := range []string{"ingest-asia", "host-images", "host-assets", "submit-embeddings", "collect-embeddings"} {
		steps = append(steps, CatalogStepReport{Name: name, Status: "not-started", Operation: name, Unit: "operations"})
	}
	return CatalogAttempt{BaseEntity: crud.BaseEntity{ID: run.DispatchID}, RunID: run.ID, Number: run.AttemptNumber, Version: 1, Status: "running", StartedAt: run.UpdatedAt, Steps: steps}
}
