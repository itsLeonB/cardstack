package entity

import (
	"time"

	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// PlayedMatch stores a gameplay record, separate from photo matching.
type PlayedMatch struct {
	crud.BaseEntity
	Version              int
	ProfileID            uuid.UUID
	CreationKey          string
	PlayedDate           time.Time `gorm:"type:date"`
	EventName            string
	FirstPlayer          string
	Notes                string
	Result               string
	DeckID               uuid.UUID
	DeckNameOverride     string
	DeckDisplayName      string
	DeckKeyPokemon       []string `gorm:"serializer:json;type:jsonb"`
	OpponentNameOverride string
	OpponentKeyPokemon   []string `gorm:"serializer:json;type:jsonb"`
}

func (PlayedMatch) TableName() string { return "played_matches" }
