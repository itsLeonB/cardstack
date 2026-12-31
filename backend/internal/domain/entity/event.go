package entity

import (
	"time"

	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

type Event struct {
	crud.BaseEntity
	ProfileID        uuid.UUID
	CreationKey      uuid.UUID
	Name             string
	Date             time.Time `gorm:"type:date"`
	Version          int
	SaveKey          uuid.UUID
	DeckID           uuid.UUID
	DeckNameOverride string
	DeckDisplayName  string
	DeckKeyPokemon   []string     `gorm:"serializer:json;type:jsonb"`
	Rounds           []EventRound `gorm:"foreignKey:EventID"`
	RoundCount       int          `gorm:"->;-:migration"`
	PlayedGameCount  int          `gorm:"->;-:migration"`
}
type EventRound struct {
	crud.BaseEntity
	EventID              uuid.UUID
	CreationKey          uuid.UUID
	Number               int
	OpponentNameOverride string
	OpponentKeyPokemon   []string `gorm:"serializer:json;type:jsonb"`
	Version              int
	PlayedGame           `gorm:"embedded"`
	ExtraGames           []PlayedGame `gorm:"serializer:json;type:jsonb"`
	RoundResult          string
}

type PlayedGame struct {
	GameID          uuid.UUID `gorm:"default:uuidv7()"`
	GameCreationKey uuid.UUID
	FirstPlayer     string
	Notes           string
	Result          string
}
