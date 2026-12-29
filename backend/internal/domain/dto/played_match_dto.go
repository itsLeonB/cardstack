package dto

import "github.com/google/uuid"

type PlayedMatchDeck struct {
	ID           uuid.UUID `json:"id"`
	NameOverride string    `json:"nameOverride"`
	DisplayName  string    `json:"displayName"`
	KeyPokemon   []string  `json:"keyPokemon"`
}

type PlayedMatchSummary struct {
	Version              int             `json:"version" minimum:"1"`
	ID                   uuid.UUID       `json:"id"`
	PlayedDate           string          `json:"playedDate" format:"date"`
	EventName            string          `json:"eventName"`
	FirstPlayer          string          `json:"firstPlayer" enum:"owner,opponent,unknown"`
	Notes                string          `json:"notes"`
	Status               string          `json:"status" enum:"in_progress,finished"`
	Result               string          `json:"result" doc:"Empty while in progress; win, loss or double_loss after explicit Finish."`
	Deck                 PlayedMatchDeck `json:"deck"`
	OpponentNameOverride string          `json:"opponentNameOverride"`
	OpponentKeyPokemon   []string        `json:"opponentKeyPokemon"`
	OpponentDisplayName  string          `json:"opponentDisplayName"`
}

type PlayedMatchLookup struct{ ProfileID, ID uuid.UUID }
type PlayedMatchRequest struct {
	PlayedMatchLookup
	Version                                                         int
	DeckID                                                          uuid.UUID
	PlayedDate, EventName, FirstPlayer, Notes, OpponentNameOverride string
	OpponentKeyPokemon                                              []string
}

type PlayedMatchCreateRequest struct {
	PlayedMatchRequest
	CreationKey string
}

type PlayedMatchListRequest struct {
	ProfileID   uuid.UUID
	Page, Limit int
}

type PlayedMatchFinishRequest struct {
	PlayedMatchLookup
	Version int
	Result  string
	Notes   *string
}
