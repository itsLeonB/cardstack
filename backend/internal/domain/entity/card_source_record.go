package entity

import (
	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/catalogidentity"
	crud "github.com/itsLeonB/go-crud"
	"gorm.io/datatypes"
)

// CardSourceRecord keeps accepted identity intact when a later observation needs review.
type CardSourceRecord struct {
	crud.BaseEntity
	Source                 string
	UpstreamID             string
	ExpansionSetID         uuid.UUID
	Name                   string
	Candidates             datatypes.JSONSlice[CardDuplicateCandidate]
	ObservedCard           Card `gorm:"serializer:json;type:jsonb"`
	Decision               string
	DecisionCardID         *uuid.UUID
	ReviewedVersion        string
	ResolvedVersion        string
	DecisionHistory        datatypes.JSONSlice[CardSourceDecision]
	ReusedNumber           bool
	ComparisonFailed       bool
	LocalImageVersion      string
	LocalImageEvidence     datatypes.JSONSlice[float32]
	Number                 string
	ReferenceURL           string
	CardID                 *uuid.UUID
	AcceptedNumber         string
	AcceptedExpansionSetID *uuid.UUID
	Reason                 string
	ImageURL               string
	ImageState             string `gorm:"default:unknown"`
	ValidatedImageVersion  string
	HostedImageVersion     string
	HostedImageKey         string
	Card                   *Card `gorm:"foreignKey:CardID"`
}

// CardDuplicateCandidate stores review evidence, not an approved identity link.
type CardDuplicateCandidate struct {
	ExpansionSetID       *uuid.UUID `json:"expansionSetId,omitempty"`
	CardID               *uuid.UUID `json:"cardId,omitempty"`
	SourceRecordID       *uuid.UUID `json:"sourceRecordId,omitempty"`
	Source               string     `json:"source"`
	UpstreamID           string     `json:"upstreamId"`
	Number               string     `json:"number"`
	Name                 string     `json:"name"`
	ImageURL             string     `json:"imageUrl"`
	ReferenceURL         string     `json:"referenceUrl"`
	Reason               string     `json:"reason"`
	Similarity           *float64   `json:"similarity,omitempty"`
	ImageVersion         string     `json:"imageVersion"`
	ComparedImageVersion string     `json:"comparedImageVersion"`
	Method               string     `json:"method"`
}

// CardSourceDecision retains the evidence an Admin used before applying a decision.
type CardSourceDecision struct {
	Evidence               string                   `json:"evidence,omitempty"`
	Decision               string                   `json:"decision"`
	CardID                 *uuid.UUID               `json:"cardId,omitempty"`
	DecisionCard           *Card                    `json:"decisionCard,omitempty"`
	ReviewVersion          string                   `json:"reviewVersion"`
	Source                 string                   `json:"source"`
	UpstreamID             string                   `json:"upstreamId"`
	ExpansionSetID         uuid.UUID                `json:"expansionSetId"`
	Number                 string                   `json:"number"`
	Name                   string                   `json:"name"`
	ReferenceURL           string                   `json:"referenceUrl"`
	ImageURL               string                   `json:"imageUrl"`
	Reason                 string                   `json:"reason"`
	Observation            Card                     `json:"observation"`
	ImageState             string                   `json:"imageState"`
	ValidatedImageVersion  string                   `json:"validatedImageVersion"`
	HostedImageVersion     string                   `json:"hostedImageVersion"`
	HostedImageKey         string                   `json:"hostedImageKey"`
	LocalImageVersion      string                   `json:"localImageVersion"`
	LocalImageEvidence     []float32                `json:"localImageEvidence"`
	ReusedNumber           bool                     `json:"reusedNumber"`
	CandidateCards         []Card                   `json:"candidateCards"`
	Candidates             []CardDuplicateCandidate `json:"candidates"`
	AcceptedCardID         *uuid.UUID               `json:"acceptedCardId,omitempty"`
	AcceptedExpansionSetID *uuid.UUID               `json:"acceptedExpansionSetId,omitempty"`
	AcceptedNumber         string                   `json:"acceptedNumber"`
	AcceptedCard           *Card                    `json:"acceptedCard,omitempty"`
}

// RoutineWork trusts saved image receipts only for a confirmed, unchanged identity.
func (record CardSourceRecord) RoutineWork() string {
	if reason := record.HoldReason(); reason != "" && reason != "metadata-unavailable" && reason != "comparison-image-unavailable" && reason != "comparison-image-failed" {
		return "review"
	}
	if record.ComparisonFailed || record.ImageState == "fetch-failed" {
		return "unfinished"
	}
	if record.Reason == "metadata-unavailable" {
		return "unfinished"
	}
	confirmed := record.CardID != nil && record.Card != nil && record.Card.ID == *record.CardID && record.AcceptedExpansionSetID != nil && *record.AcceptedExpansionSetID == record.ExpansionSetID && record.Card.ExpansionSetID == record.ExpansionSetID && catalogidentity.CardNumberKey(record.Number) == catalogidentity.CardNumberKey(record.AcceptedNumber) && record.AcceptedNumber != ""
	if confirmed && record.ValidatedImageVersion != "" {
		if record.ImageState == "hosted" && record.HostedImageKey != "" && record.HostedImageVersion == record.ValidatedImageVersion {
			if record.Source == SourcePokemonAsia {
				return "final"
			}
			return "check-asia"
		}
		if record.ImageState == "validated" {
			return "hosting-only"
		}
	}
	return "unfinished"
}

func (record CardSourceRecord) HoldReason() string {
	if record.Reason != "" {
		return record.Reason
	}
	if record.CardID == nil && record.AcceptedExpansionSetID != nil {
		return "linked-card-deleted"
	}
	return ""
}
