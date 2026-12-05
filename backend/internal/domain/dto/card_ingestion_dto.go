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

type IngestCardRequest struct {
	Card        entity.Card
	Observation CardSourceObservation
}

type CardDuplicateCheck struct {
	Card   entity.Card
	Record entity.CardSourceRecord
	Cards  []entity.Card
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
	ExpansionSetID uuid.UUID
}

type CardSourceResolution struct {
	ID             uuid.UUID
	ExpansionSetID uuid.UUID
	Decision       string
	CardID         *uuid.UUID
	ReviewVersion  string
}

type CardSourceRecord struct {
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
