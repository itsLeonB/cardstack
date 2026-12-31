package dto

import "github.com/google/uuid"

type DeckKeyPokemon struct {
	Name string       `json:"name"`
	Card *CardSummary `json:"card" doc:"A published representative, or null if this name has left the catalog."`
}

type DeckSummary struct {
	ID           uuid.UUID        `json:"id"`
	NameOverride string           `json:"nameOverride"`
	DisplayName  string           `json:"displayName"`
	Archived     bool             `json:"archived"`
	KeyPokemon   []DeckKeyPokemon `json:"keyPokemon"`
}

type DeckListRequest struct {
	IncludeArchived bool
	ProfileID       uuid.UUID
	Page            int
	Limit           int
}

type DeckLookup struct {
	ProfileID uuid.UUID
	ID        uuid.UUID
}

type DeckArchiveRequest struct {
	DeckLookup
	Archived bool
}

type DeckRequest struct {
	DeckLookup
	NameOverride      string
	KeyPokemonCardIDs []uuid.UUID
}

type DeckPokemonSearch struct {
	Search string
	Page   int
	Limit  int
}
