package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
	"gorm.io/datatypes"
)

type CatalogIngestionOutcomes struct {
	Sources               []CatalogSourceReport `json:"sources,omitempty" gorm:"-"`
	Version               int                   `json:"version,omitempty"`
	SourceCountsAvailable *bool                 `json:"sourceCountsAvailable,omitempty"`
	// MissingImages retains the mixed source-record/legacy-Card count from old runs.
	MissingImages           int  `json:"missingImages"`
	CardsWithoutHostedImage *int `json:"cardsWithoutHostedImage,omitempty"`
	MissingSourceImages     int  `json:"missingSourceImages"`
	InvalidSourceImages     int  `json:"invalidSourceImages"`
	HostingOnly             int  `json:"hostingOnly"`
	RetryableErrors         int  `json:"retryableErrors"`
	ImageRepairs            int  `json:"imageRepairs"`
	MetadataTakeovers       int  `json:"metadataTakeovers"`
	NewCards                int  `json:"newCards"`
	Skipped                 int  `json:"skipped"`
	PendingReview           int  `json:"pendingReview"`
}

// CatalogRun keeps the next operation, its last safe failure and ingestion outcomes.
type CatalogRun struct {
	crud.BaseEntity
	State            string
	Step             string
	SafeError        string
	Outcomes         CatalogIngestionOutcomes `gorm:"embedded;embeddedPrefix:ingestion_"`
	DispatchID       uuid.UUID
	AttemptNumber    int
	LegacyOutcomes   *CatalogIngestionOutcomes      `gorm:"serializer:json;type:jsonb"`
	ConfirmedUnknown datatypes.JSONSlice[uuid.UUID] `gorm:"type:jsonb;not null;default:'[]'"`
}
