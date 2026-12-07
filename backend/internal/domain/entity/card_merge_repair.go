package entity

import (
	"time"

	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
	"gorm.io/datatypes"
)

// CardMergeRepair retains preview evidence and the committed result, never ID resolution.
type CardMergeRepair struct {
	crud.BaseEntity
	CardAID             uuid.UUID
	CardBID             uuid.UUID
	RequestedSurvivorID *uuid.UUID
	SurvivorID          *uuid.UUID
	RetiredID           *uuid.UUID
	Fingerprint         string
	Before              datatypes.JSON
	After               datatypes.JSON
	CompletedAt         *time.Time
}

func (CardMergeRepair) TableName() string { return "card_merge_repairs" }
