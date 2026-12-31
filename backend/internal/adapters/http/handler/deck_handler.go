package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
)

type DeckHandler struct{ decks service.DeckService }

func NewDeckHandler(decks service.DeckService) *DeckHandler { return &DeckHandler{decks: decks} }

type deckBody struct {
	NameOverride      string      `json:"nameOverride,omitempty" maxLength:"200" doc:"Optional name; blank uses the Key Pokémon names joined with / ."`
	KeyPokemonCardIDs []uuid.UUID `json:"keyPokemonCardIds" required:"true" minItems:"1" doc:"Published Pokémon card IDs. Exact full printed names identify Key Pokémon across art and Expansion Sets."`
}

type createDeckInput struct{ Body deckBody }
type updateDeckInput struct {
	ID   uuid.UUID `path:"id"`
	Body deckBody
}
type deckIDInput struct {
	ID uuid.UUID `path:"id"`
}

type archiveDeckInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Archived bool `json:"archived"`
	}
}
type listDecksInput struct {
	IncludeArchived bool `query:"includeArchived" default:"false" doc:"Include archived Decks for library management, not Event selection."`
	Page            int  `query:"page" default:"1" minimum:"1"`
	Limit           int  `query:"limit" default:"24" minimum:"1" maximum:"100"`
}
type searchDeckPokemonInput struct {
	Search string `query:"search" maxLength:"64"`
	Page   int    `query:"page" default:"1" minimum:"1"`
	Limit  int    `query:"limit" default:"24" minimum:"1" maximum:"100"`
}

func (h *DeckHandler) create(ctx context.Context, in createDeckInput) (dto.DeckSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return h.decks.Create(ctx, dto.DeckRequest{DeckLookup: dto.DeckLookup{ProfileID: profileID}, NameOverride: in.Body.NameOverride, KeyPokemonCardIDs: in.Body.KeyPokemonCardIDs})
}

func (h *DeckHandler) update(ctx context.Context, in updateDeckInput) (dto.DeckSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return h.decks.Update(ctx, dto.DeckRequest{DeckLookup: dto.DeckLookup{ProfileID: profileID, ID: in.ID}, NameOverride: in.Body.NameOverride, KeyPokemonCardIDs: in.Body.KeyPokemonCardIDs})
}

func (h *DeckHandler) get(ctx context.Context, in deckIDInput) (dto.DeckSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return h.decks.Get(ctx, dto.DeckLookup{ProfileID: profileID, ID: in.ID})
}

func (h *DeckHandler) setArchived(ctx context.Context, in archiveDeckInput) error {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return err
	}
	return h.decks.SetArchived(ctx, dto.DeckArchiveRequest{DeckLookup: dto.DeckLookup{ProfileID: profileID, ID: in.ID}, Archived: in.Body.Archived})
}

func (h *DeckHandler) delete(ctx context.Context, in deckIDInput) error {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return err
	}
	return h.decks.Delete(ctx, dto.DeckLookup{ProfileID: profileID, ID: in.ID})
}

func (h *DeckHandler) list(ctx context.Context, in listDecksInput) ([]dto.DeckSummary, dto.PaginationMeta, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return nil, dto.PaginationMeta{}, err
	}
	return h.decks.List(ctx, dto.DeckListRequest{ProfileID: profileID, Page: in.Page, Limit: in.Limit, IncludeArchived: in.IncludeArchived})
}

func (h *DeckHandler) searchPokemon(ctx context.Context, in searchDeckPokemonInput) ([]dto.CardSummary, dto.PaginationMeta, error) {
	return h.decks.SearchPokemon(ctx, dto.DeckPokemonSearch{Search: in.Search, Page: in.Page, Limit: in.Limit})
}

func (h *DeckHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{
		endpoint.NewNoBody(endpoint.NoBodyEndpoint[deckIDInput]{OperationID: "delete-deck", Method: http.MethodDelete, Path: "/decks/{id}", Summary: "Permanently delete an owned Deck only when no Event or legacy Match uses it", Tags: []string{"decks"}, Secured: true, HandlerFunc: h.delete}),
		endpoint.NewNoBody(endpoint.NoBodyEndpoint[archiveDeckInput]{OperationID: "set-deck-archived", Method: http.MethodPut, Path: "/decks/{id}/archive", Summary: "Archive or restore an owned Deck without changing play history", Tags: []string{"decks"}, Secured: true, HandlerFunc: h.setArchived}),
		endpoint.New(endpoint.Endpoint[createDeckInput, dto.DeckSummary]{OperationID: "create-deck", Method: http.MethodPost, Path: "/decks", Summary: "Create a private personal Deck", Tags: []string{"decks"}, SuccessCode: http.StatusCreated, Secured: true, HandlerFunc: h.create}),
		endpoint.NewWithMeta(endpoint.EndpointWithMeta[listDecksInput, []dto.DeckSummary, dto.PaginationMeta]{OperationID: "list-decks", Method: http.MethodGet, Path: "/decks", Summary: "List the current user's personal Decks", Tags: []string{"decks"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.list}),
		endpoint.NewWithMeta(endpoint.EndpointWithMeta[searchDeckPokemonInput, []dto.CardSummary, dto.PaginationMeta]{OperationID: "search-deck-key-pokemon", Method: http.MethodGet, Path: "/decks/key-pokemon", Summary: "Search published Pokémon, grouped by exact full printed name before pagination", Tags: []string{"decks"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.searchPokemon}),
		endpoint.New(endpoint.Endpoint[deckIDInput, dto.DeckSummary]{OperationID: "get-deck", Method: http.MethodGet, Path: "/decks/{id}", Summary: "Get one of the current user's personal Decks", Tags: []string{"decks"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.get}),
		endpoint.New(endpoint.Endpoint[updateDeckInput, dto.DeckSummary]{OperationID: "update-deck", Method: http.MethodPut, Path: "/decks/{id}", Summary: "Replace one of the current user's personal Decks", Tags: []string{"decks"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.update}),
	}
}
