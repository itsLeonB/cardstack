package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

type CatalogIngestionOutcomes struct {
	MissingImages     int `json:"missingImages"`
	HostingOnly       int `json:"hostingOnly"`
	RetryableErrors   int `json:"retryableErrors"`
	ImageRepairs      int `json:"imageRepairs"`
	MetadataTakeovers int `json:"metadataTakeovers"`
	NewCards          int `json:"newCards"`
	Skipped           int `json:"skipped"`
	PendingReview     int `json:"pendingReview"`
}

// CatalogRun keeps the next operation, its last safe failure and ingestion outcomes.
type CatalogRun struct {
	crud.BaseEntity
	State      string
	Step       string
	SafeError  string
	Outcomes   CatalogIngestionOutcomes `gorm:"embedded;embeddedPrefix:ingestion_"`
	DispatchID uuid.UUID
}
