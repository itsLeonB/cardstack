package dto

import (
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

type CatalogRunLookup struct {
	ID                       uuid.UUID
	Attempt                  int
	PreviewToken             string
	ConfirmUnknownAcceptance bool
}

type CatalogWorkerStatus struct {
	Status string `json:"status"`
}

type CatalogRestartWork struct {
	SourceRecords      map[string]int64 `json:"sourceRecords"`
	ImageCards         int64            `json:"imageCards"`
	EligibleEmbeddings int64            `json:"eligibleEmbeddings"`
	KnownJobs          []string         `json:"knownJobs" nullable:"false"`
	UnknownSubmissions []uuid.UUID      `json:"unknownSubmissions" nullable:"false"`
}

type CatalogRestartPreview struct {
	Token                string             `json:"token"`
	Step                 string             `json:"step"`
	Retained             []string           `json:"retained" nullable:"false"`
	Repeated             []string           `json:"repeated" nullable:"false"`
	RequiresConfirmation bool               `json:"requiresConfirmation"`
	Work                 CatalogRestartWork `json:"work"`
}

type CatalogAttemptLookup struct {
	RunID  uuid.UUID
	Number int
}

// CatalogAttemptHistory limits report evidence to earlier attempts; selector metadata remains complete.
type CatalogAttemptHistory struct {
	RunID  uuid.UUID
	Before int
}

// CatalogRunDispatch stays between the API and worker; it is not a public run field.
type CatalogRunDispatch struct {
	ID         uuid.UUID
	DispatchID uuid.UUID
}

type CatalogRun struct {
	LegacyOutcomes *entity.CatalogIngestionOutcomes `json:"legacyOutcomes,omitempty"`
	AttemptNumber  int                              `json:"attemptNumber"`
	Attempt        *CatalogAttempt                  `json:"attempt"`
	Outcomes       entity.CatalogIngestionOutcomes  `json:"outcomes"`
	ID             uuid.UUID                        `json:"id"`
	State          string                           `json:"state"`
	Step           string                           `json:"step"`
	Error          string                           `json:"error"`
	CreatedAt      time.Time                        `json:"createdAt"`
	UpdatedAt      time.Time                        `json:"updatedAt"`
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

type CatalogRecoveryFailure struct {
	Step string `json:"step"`
	entity.CatalogFailureReport
}

type CatalogRecovery struct {
	ComparedTo int                      `json:"comparedTo"`
	Recovered  []CatalogRecoveryFailure `json:"recovered" nullable:"false"`
	Recurring  []CatalogRecoveryFailure `json:"recurring" nullable:"false"`
	New        []CatalogRecoveryFailure `json:"new" nullable:"false"`
	Unresolved []CatalogRecoveryFailure `json:"unresolved" nullable:"false"`
}

type CatalogAttemptTotals struct {
	StepStatuses  map[string]int `json:"stepStatuses"`
	NewCards      *int           `json:"newCards"`
	UpdatedCards  *int           `json:"updatedCards"`
	PendingReview *int           `json:"pendingReview"`
	ImageRepairs  *int64         `json:"imageRepairs"`
	WarningGroups int            `json:"warningGroups"`
	FailureGroups int            `json:"failureGroups"`
}

// CatalogAttempt contains only safe evidence recorded during this execution.
type CatalogAttempt struct {
	Summary     CatalogAttemptTotals       `json:"summary"`
	Recovery    *CatalogRecovery           `json:"recovery,omitempty"`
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
