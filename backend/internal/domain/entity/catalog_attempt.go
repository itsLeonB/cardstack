package entity

import (
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
)

// CatalogAttempt is evidence only; checkpoints and provider jobs still own recovery.
type CatalogAttempt struct {
	crud.BaseEntity
	RunID       uuid.UUID
	Number      int
	Version     int
	Complete    bool
	Status      string
	StartedAt   time.Time
	HeartbeatAt *time.Time
	FinishedAt  *time.Time
	Steps       []CatalogStepReport `gorm:"serializer:json"`
}

type CatalogStepReport struct {
	Processed     *int64                    `json:"processed,omitempty"`
	Total         *int64                    `json:"total,omitempty"`
	Failures      []CatalogFailureReport    `json:"failures,omitempty"`
	Evidence      []CatalogOperationReport  `json:"evidence,omitempty"`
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

const (
	CatalogIngest            = "ingest-asia"
	CatalogHostImages        = "host-images"
	CatalogHostAssets        = "host-assets"
	CatalogSubmitEmbeddings  = "submit-embeddings"
	CatalogCollectEmbeddings = "collect-embeddings"
)

type CatalogOperationReport struct {
	FailureCode string               `json:"failureCode,omitempty"`
	Name        string               `json:"name"`
	Origin      string               `json:"origin"`
	RecordedAt  time.Time            `json:"recordedAt"`
	Counts      []CatalogReportCount `json:"counts" nullable:"false"`
}

type CatalogReportCount struct {
	Name  string `json:"name"`
	Unit  string `json:"unit"`
	Kind  string `json:"kind" enum:"snapshot,attempt-change"`
	Value *int64 `json:"value"`
}

type CatalogSourceReport struct {
	FetchedDetails    map[string]bool        `json:"-"`
	RecheckedDetails  []string               `json:"recheckedDetails,omitempty"`
	Source            string                 `json:"source"`
	Status            string                 `json:"status"`
	Version           int                    `json:"version,omitempty"`
	ExpansionSets     *int                   `json:"expansionSets"`
	DiscoveredRecords int                    `json:"discoveredRecords"`
	ListingSize       *int                   `json:"listingSize"`
	Processed         int                    `json:"processed"`
	Failed            int                    `json:"failed"`
	Unchanged         int                    `json:"unchanged"`
	PendingReview     int                    `json:"pendingReview"`
	NewCards          int                    `json:"newCards"`
	MetadataChanges   int                    `json:"metadataChanges"`
	MetadataTakeovers int                    `json:"metadataTakeovers"`
	BlockedCreations  *int                   `json:"blockedCreations"`
	BlockedReason     string                 `json:"blockedReason,omitempty"`
	Failures          []CatalogSourceFailure `json:"failures,omitempty"`
}

type CatalogSourceFailure struct {
	Code      string `json:"code,omitempty"`
	RecordID  string `json:"recordId,omitempty"`
	Operation string `json:"operation"`
	Reason    string `json:"reason"`
}

func NewCatalogAttempt(run CatalogRun) CatalogAttempt {
	steps := ezutil.MapSlice([]string{CatalogIngest, CatalogHostImages, CatalogHostAssets, CatalogSubmitEmbeddings, CatalogCollectEmbeddings}, func(name string) CatalogStepReport {
		return CatalogStepReport{Name: name, Status: "not-started", Operation: name, Unit: "operations"}
	})
	return CatalogAttempt{BaseEntity: crud.BaseEntity{ID: run.DispatchID}, RunID: run.ID, Number: run.AttemptNumber, Version: 2, Status: "running", StartedAt: run.UpdatedAt, Steps: steps}
}
