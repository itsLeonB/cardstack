package dto

import (
	"time"

	"github.com/google/uuid"
)

type EventSummary struct {
	RoundCount      int             `json:"roundCount" minimum:"0" doc:"Total Rounds, including those hidden by filters."`
	PlayedGameCount int             `json:"playedGameCount" minimum:"0" doc:"Total Played Games, including those hidden by filters."`
	ID              uuid.UUID       `json:"id"`
	Name            string          `json:"name"`
	Date            string          `json:"date" format:"date"`
	CreatedAt       time.Time       `json:"createdAt"`
	Version         int             `json:"version" minimum:"1"`
	Deck            PlayedMatchDeck `json:"deck"`
	Rounds          []RoundSummary  `json:"rounds"`
}
type RoundSummary struct {
	PlayedGameCount      int                 `json:"playedGameCount" minimum:"1"`
	ID                   uuid.UUID           `json:"id"`
	Number               int                 `json:"number" minimum:"1"`
	Status               string              `json:"status" enum:"in_progress,finished"`
	Result               string              `json:"result,omitempty" enum:"win,loss,double_loss"`
	OpponentNameOverride string              `json:"opponentNameOverride"`
	OpponentKeyPokemon   []string            `json:"opponentKeyPokemon"`
	OpponentDisplayName  string              `json:"opponentDisplayName"`
	Games                []PlayedGameSummary `json:"games" minItems:"1" maxItems:"3"`
	Game                 PlayedGameSummary   `json:"game"`
}

type AddPlayedGameResult struct {
	RoundSummary
	AddedGameID uuid.UUID `json:"addedGameId"`
}
type PlayedGameSummary struct {
	Number      int       `json:"number" minimum:"1" maximum:"3"`
	ID          uuid.UUID `json:"id"`
	Version     int       `json:"version" minimum:"1"`
	FirstPlayer string    `json:"firstPlayer" enum:"owner,opponent,unknown"`
	Notes       string    `json:"notes"`
	Result      string    `json:"result,omitempty" enum:"win,loss,double_loss"`
}
type EventLookup struct{ ProfileID, EventID uuid.UUID }

type EventDeleteRequest struct {
	EventLookup
	RoundCount, PlayedGameCount int
}

type RoundLookup struct {
	EventLookup
	RoundID uuid.UUID
}
type EventListRequest struct {
	ProfileID, DeckID uuid.UUID
	Status            string
	Page, Limit       int
}
type EventCreateRequest struct {
	ProfileID, CreationKey, DeckID uuid.UUID
	Name, Date                     string
}

// EventUpdateRequest keeps the recorded Deck when DeckID is nil.
type EventUpdateRequest struct {
	EventLookup
	DeckID, SaveKey uuid.UUID
	Name, Date      string
	Version         int
}

type RoundRequest struct {
	EventLookup
	OpponentNameOverride, FirstPlayer, Notes, Result string
	OpponentKeyPokemon                               []string
}
type RoundCreateRequest struct {
	RoundRequest
	CreationKey uuid.UUID
}
type AddPlayedGameRequest struct {
	RoundLookup
	Version     int
	CreationKey uuid.UUID
}

type DeletePlayedGameRequest struct {
	RoundLookup
	Version int
	GameID  uuid.UUID
}

type RoundUpdateRequest struct {
	GameID *uuid.UUID
	RoundRequest
	RoundID uuid.UUID
	Version int
}
