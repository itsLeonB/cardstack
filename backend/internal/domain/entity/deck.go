package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
	"gorm.io/datatypes"
)

type Deck struct {
	crud.BaseEntity
	ProfileID       uuid.UUID                   `gorm:"type:uuid;not null;index"`
	NameOverride    string                      `gorm:"not null;default:''"`
	KeyPokemonNames datatypes.JSONSlice[string] `gorm:"type:jsonb;not null"`
}

func (Deck) TableName() string { return "decks" }
