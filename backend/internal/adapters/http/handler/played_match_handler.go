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

type PlayedMatchBody struct {
	DeckID               uuid.UUID `json:"deckId" required:"true"`
	PlayedDate           string    `json:"playedDate,omitempty" format:"date" doc:"Played date, YYYY-MM-DD; omitted defaults to today (UTC)."`
	EventName            string    `json:"eventName,omitempty" maxLength:"200"`
	FirstPlayer          string    `json:"firstPlayer,omitempty" enum:"owner,opponent,unknown"`
	Notes                string    `json:"notes,omitempty" maxLength:"10000"`
	OpponentNameOverride string    `json:"opponentNameOverride,omitempty" maxLength:"200" doc:"Optional opponent Deck name, not a person's name."`
	OpponentKeyPokemon   []string  `json:"opponentKeyPokemon,omitempty" maxItems:"100" doc:"Exact full printed names from the Deck Key Pokémon catalog; empty means unknown."`
}

func (b PlayedMatchBody) toRequest(lookup dto.PlayedMatchLookup) dto.PlayedMatchRequest {
	return dto.PlayedMatchRequest{PlayedMatchLookup: lookup, DeckID: b.DeckID, PlayedDate: b.PlayedDate, EventName: b.EventName, FirstPlayer: b.FirstPlayer, Notes: b.Notes, OpponentNameOverride: b.OpponentNameOverride, OpponentKeyPokemon: b.OpponentKeyPokemon}
}

type createPlayedMatchInput struct {
	Body struct {
		PlayedMatchBody
		CreationKey string `json:"creationKey" required:"true" minLength:"1" maxLength:"100" pattern:"^[^\\x00]+$" doc:"Owner-scoped submission key. Reuse on retry to return the saved Match without applying replayed fields, even after the Deck or catalog changes."`
	}
}
type playedMatchIDInput struct {
	ID uuid.UUID `path:"id"`
}

func (h *PlayedMatchHandler) create(ctx context.Context, in createPlayedMatchInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return h.matches.Create(ctx, dto.PlayedMatchCreateRequest{PlayedMatchRequest: in.Body.toRequest(dto.PlayedMatchLookup{ProfileID: profileID}), CreationKey: in.Body.CreationKey})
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
	Body struct {
		PlayedMatchBody
		Version int `json:"version" required:"true" minimum:"1"`
	}
}

func (h *PlayedMatchHandler) update(ctx context.Context, in updatePlayedMatchInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	req := in.Body.toRequest(dto.PlayedMatchLookup{ProfileID: profileID, ID: in.ID})
	req.Version = in.Body.Version
	return h.matches.Update(ctx, req)
}

type finishPlayedMatchInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		Version int     `json:"version" required:"true" minimum:"1"`
		Result  string  `json:"result" required:"true" enum:"win,loss,double_loss"`
		Notes   *string `json:"notes,omitempty" maxLength:"10000" doc:"Omitted keeps the saved notes; an empty string clears them."`
	}
}

func (h *PlayedMatchHandler) finish(ctx context.Context, in finishPlayedMatchInput) (dto.PlayedMatchSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return h.matches.Finish(ctx, dto.PlayedMatchFinishRequest{PlayedMatchLookup: dto.PlayedMatchLookup{ProfileID: profileID, ID: in.ID}, Version: in.Body.Version, Result: in.Body.Result, Notes: in.Body.Notes})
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
