package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// CardSourceRecord keeps accepted identity intact when a later observation needs review.
type CardSourceRecord struct {
	crud.BaseEntity
	Source                 string
	UpstreamID             string
	ExpansionSetID         uuid.UUID
	Number                 string
	ReferenceURL           string
	CardID                 *uuid.UUID
	AcceptedNumber         string
	AcceptedExpansionSetID *uuid.UUID
	Reason                 string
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
