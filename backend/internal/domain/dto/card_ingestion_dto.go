package dto

import (
	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

type CardSourceObservation struct {
	Source       string
	UpstreamID   string
	Number       string
	ReferenceURL string
	ReusedNumber bool
}

type CardSourceDiscovery struct {
	ExpansionSetID uuid.UUID
	Source         string
	UpstreamID     string
	ReferenceURL   string
	RarityID       uuid.UUID
}

// CardDiscoveryEvent reports observations without controlling ingestion or retry policy.
type CardDiscoveryEvent struct {
	Cause     error
	Source    string
	Operation string
	Count     int
	Failed    bool
	RecordID  string
	Outcome   string
}

type IngestCardRequest struct {
	ImageSource string
	Card        entity.Card
	Observation CardSourceObservation
}

type CardDuplicateCheck struct {
	ImageSource string
	Card        entity.Card
	Record      entity.CardSourceRecord
	Cards       []entity.Card
}

type ObserveCollectorRequest struct {
	ExpansionSetID uuid.UUID
	Cards          []IngestCardRequest
}

type IngestCardResult struct {
	RetryableError bool
	Outcome        string
	Card           entity.Card
	State          string
	Reason         string
}

type CardSourceListRequest struct {
	Routine        bool
	Source         string
	UpstreamIDs    []string
	ExpansionSetID uuid.UUID
}

type CardReviewListRequest struct {
	ExpansionSetID uuid.UUID
	View           string
	Reason         string
	Page           int
	Limit          int
}

type CardReviewSetCount struct {
	ExpansionSetID uuid.UUID `json:"expansionSetId"`
	Pending        int       `json:"pending"`
	Saved          int       `json:"saved"`
}

type CardReviewMeta struct {
	ExpansionSets []CardReviewSetCount `json:"expansionSets"`
	PaginationMeta
	Pending    int      `json:"pending"`
	PendingAll int      `json:"pendingAll"`
	Saved      int      `json:"saved"`
	Reasons    []string `json:"reasons"`
}

type CardSourceResolution struct {
	ID             uuid.UUID
	ExpansionSetID uuid.UUID
	Decision       string
	CardID         *uuid.UUID
	ReviewVersion  string
}

type CardSourceRecord struct {
	AcceptedCard           *AdminCard                      `json:"acceptedCard,omitempty"`
	RarityID               uuid.UUID                       `json:"-"`
	ReviewVersion          string                          `json:"reviewVersion"`
	Decision               string                          `json:"decision"`
	DecisionHistory        []entity.CardSourceDecision     `json:"decisionHistory"`
	DecisionCardID         *uuid.UUID                      `json:"decisionCardId,omitempty"`
	ID                     uuid.UUID                       `json:"id"`
	Source                 string                          `json:"source"`
	UpstreamID             string                          `json:"upstreamId"`
	ExpansionSetID         uuid.UUID                       `json:"expansionSetId"`
	Name                   string                          `json:"name"`
	Candidates             []entity.CardDuplicateCandidate `json:"candidates"`
	Number                 string                          `json:"number"`
	ReferenceURL           string                          `json:"referenceUrl"`
	CardID                 *uuid.UUID                      `json:"cardId,omitempty"`
	AcceptedNumber         string                          `json:"acceptedNumber"`
	AcceptedExpansionSetID *uuid.UUID                      `json:"acceptedExpansionSetId,omitempty"`
	Reason                 string                          `json:"reason"`
	ImageURL               string                          `json:"imageUrl"`
	ImageState             string                          `json:"imageState"`
	ValidatedImageVersion  string                          `json:"validatedImageVersion"`
	HostedImageVersion     string                          `json:"hostedImageVersion"`
	HostedImageKey         string                          `json:"hostedImageKey"`
	Selected               bool                            `json:"selected"`
	Final                  bool                            `json:"final"`
	Work                   string                          `json:"work"`
}

type CardReviewBatchRequest struct {
	ExpansionSetID uuid.UUID
	Decision       string
	Version        string
}

type CardReviewBatchItem struct {
	Review CardSourceRecord `json:"review"`
	Target *AdminCard       `json:"target,omitempty"`
}

type CardReviewBatchPreview struct {
	ExpansionSetID uuid.UUID             `json:"expansionSetId"`
	Decision       string                `json:"decision"`
	Count          int                   `json:"count"`
	Version        string                `json:"version"`
	Reviews        []CardReviewBatchItem `json:"reviews"`
}

type CardReviewBatchResult struct {
	Count   int                `json:"count"`
	Reviews []CardSourceRecord `json:"reviews"`
}
