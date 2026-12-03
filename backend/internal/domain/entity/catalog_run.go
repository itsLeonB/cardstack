package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// CatalogRun keeps only the next operation and its last safe failure.
type CatalogRun struct {
	crud.BaseEntity
	State      string
	Step       string
	SafeError  string
	DispatchID uuid.UUID
}
