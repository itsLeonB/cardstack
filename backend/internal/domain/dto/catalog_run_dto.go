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
	Outcomes  entity.CatalogIngestionOutcomes `json:"outcomes"`
	ID        uuid.UUID                       `json:"id"`
	State     string                          `json:"state"`
	Step      string                          `json:"step"`
	Error     string                          `json:"error"`
	CreatedAt time.Time                       `json:"createdAt"`
	UpdatedAt time.Time                       `json:"updatedAt"`
}

type CatalogRunAdmission struct {
	Admitted bool       `json:"admitted"`
	Run      CatalogRun `json:"run"`
}

type CatalogRunView struct {
	Active   *CatalogRun `json:"active"`
	Selected *CatalogRun `json:"selected"`
}
