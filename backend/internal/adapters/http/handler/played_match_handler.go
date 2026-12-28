package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
)

type PlayedMatchHandler struct{ matches service.PlayedMatchService }

func NewPlayedMatchHandler(matches service.PlayedMatchService) *PlayedMatchHandler {
	return &PlayedMatchHandler{matches: matches}
}

type playedMatchBody struct {
	DeckID               uuid.UUID `json:"deckId" required:"true"`
	PlayedDate           string    `json:"playedDate,omitempty" format:"date" doc:"Played date, YYYY-MM-DD; omitted defaults to today (UTC)."`
	EventName            string    `json:"eventName,omitempty" maxLength:"200"`
	FirstPlayer          string    `json:"firstPlayer,omitempty" enum:"owner,opponent,unknown"`
	Notes                string    `json:"notes,omitempty" maxLength:"10000"`
	OpponentNameOverride string    `json:"opponentNameOverride,omitempty" maxLength:"200" doc:"Optional opponent Deck name, not a person's name."`
	OpponentKeyPokemon   []string  `json:"opponentKeyPokemon,omitempty" maxItems:"100" doc:"Exact full printed names from the Deck Key Pokémon catalog; empty means unknown."`
}

type createPlayedMatchInput struct{ Body playedMatchBody }
type playedMatchIDInput struct {
	ID uuid.UUID `path:"id"`
}

func (h *PlayedMatchHandler) create(ctx context.Context, in createPlayedMatchInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return h.matches.Create(ctx, dto.PlayedMatchRequest{PlayedMatchLookup: dto.PlayedMatchLookup{ProfileID: profileID}, DeckID: in.Body.DeckID, PlayedDate: in.Body.PlayedDate, EventName: in.Body.EventName, FirstPlayer: in.Body.FirstPlayer, Notes: in.Body.Notes, OpponentNameOverride: in.Body.OpponentNameOverride, OpponentKeyPokemon: in.Body.OpponentKeyPokemon})
}

func (h *PlayedMatchHandler) get(ctx context.Context, in playedMatchIDInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return h.matches.Get(ctx, dto.PlayedMatchLookup{ProfileID: profileID, ID: in.ID})
}

type updatePlayedMatchInput struct {
	ID   uuid.UUID `path:"id"`
	Body playedMatchBody
}

func (h *PlayedMatchHandler) update(ctx context.Context, in updatePlayedMatchInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return h.matches.Update(ctx, dto.PlayedMatchRequest{PlayedMatchLookup: dto.PlayedMatchLookup{ProfileID: profileID, ID: in.ID}, DeckID: in.Body.DeckID, PlayedDate: in.Body.PlayedDate, EventName: in.Body.EventName, FirstPlayer: in.Body.FirstPlayer, Notes: in.Body.Notes, OpponentNameOverride: in.Body.OpponentNameOverride, OpponentKeyPokemon: in.Body.OpponentKeyPokemon})
}

type finishPlayedMatchInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Result string  `json:"result" required:"true" enum:"win,loss,double_loss"`
		Notes  *string `json:"notes,omitempty" maxLength:"10000" doc:"Omitted keeps the saved notes; an empty string clears them."`
	}
}

func (h *PlayedMatchHandler) finish(ctx context.Context, in finishPlayedMatchInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return h.matches.Finish(ctx, dto.PlayedMatchFinishRequest{PlayedMatchLookup: dto.PlayedMatchLookup{ProfileID: profileID, ID: in.ID}, Result: in.Body.Result, Notes: in.Body.Notes})
}

type listPlayedMatchesInput struct {
	Page  int `query:"page" default:"1" minimum:"1"`
	Limit int `query:"limit" default:"24" minimum:"1" maximum:"100"`
}

func (h *PlayedMatchHandler) list(ctx context.Context, in listPlayedMatchesInput) ([]dto.PlayedMatchSummary, dto.PaginationMeta, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return nil, dto.PaginationMeta{}, err
	}
	return h.matches.List(ctx, dto.PlayedMatchListRequest{ProfileID: profileID, Page: in.Page, Limit: in.Limit})
}

func (h *PlayedMatchHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{
		endpoint.NewWithMeta(endpoint.EndpointWithMeta[listPlayedMatchesInput, []dto.PlayedMatchSummary, dto.PaginationMeta]{OperationID: "list-played-matches", Method: http.MethodGet, Path: "/matches", Summary: "List owned Matches by newest played date", Tags: []string{"matches"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.list}),
		endpoint.New(endpoint.Endpoint[finishPlayedMatchInput, dto.PlayedMatchSummary]{OperationID: "finish-played-match", Method: http.MethodPost, Path: "/matches/{id}/finish", Summary: "Finish an owned Match with an explicitly selected result", Tags: []string{"matches"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.finish}),
		endpoint.New(endpoint.Endpoint[updatePlayedMatchInput, dto.PlayedMatchSummary]{OperationID: "update-played-match", Method: http.MethodPut, Path: "/matches/{id}", Summary: "Replace an owned in-progress Match", Tags: []string{"matches"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.update}),
		endpoint.New(endpoint.Endpoint[createPlayedMatchInput, dto.PlayedMatchSummary]{OperationID: "create-played-match", Method: http.MethodPost, Path: "/matches", Summary: "Create a private played Match", Tags: []string{"matches"}, SuccessCode: http.StatusCreated, Secured: true, HandlerFunc: h.create}),
		endpoint.New(endpoint.Endpoint[playedMatchIDInput, dto.PlayedMatchSummary]{OperationID: "get-played-match", Method: http.MethodGet, Path: "/matches/{id}", Summary: "Get an owned played Match", Tags: []string{"matches"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.get}),
	}
}
