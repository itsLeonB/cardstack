package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

type Deck struct {
	crud.BaseEntity
	ProfileID    uuid.UUID        `gorm:"type:uuid;not null;index"`
	NameOverride string           `gorm:"not null;default:''"`
	KeyPokemon   []DeckKeyPokemon `gorm:"foreignKey:DeckID"`
}

func (Deck) TableName() string { return "decks" }

type DeckKeyPokemon struct {
	DeckID   uuid.UUID `gorm:"primaryKey"`
	Name     string
	Position int `gorm:"primaryKey;autoIncrement:false"`
}

func (DeckKeyPokemon) TableName() string { return "deck_key_pokemon" }
