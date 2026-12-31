package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
)

type EventHandler struct{ events service.EventService }

func NewEventHandler(events service.EventService) *EventHandler { return &EventHandler{events: events} }

type createEventInput struct {
	Body struct {
		CreationKey uuid.UUID `json:"creationKey" required:"true"`
		Name        string    `json:"name" required:"true" minLength:"1" maxLength:"200"`
		Date        string    `json:"date" required:"true" format:"date"`
		DeckID      uuid.UUID `json:"deckId" required:"true"`
	}
}
type updateEventInput struct {
	EventID uuid.UUID `path:"eventId"`
	Body    struct {
		Name    string    `json:"name" required:"true" minLength:"1" maxLength:"200"`
		Date    string    `json:"date" required:"true" format:"date"`
		DeckID  uuid.UUID `json:"deckId,omitempty" doc:"Omit to keep the recorded Deck details. Send to replace them."`
		Version int       `json:"version" required:"true" minimum:"1"`
		SaveKey uuid.UUID `json:"saveKey" required:"true" doc:"Unique identifier for this save. Reuse only when retrying the same payload."`
	}
}
type getEventInput struct {
	EventID uuid.UUID `path:"eventId"`
}

type deleteEventInput struct {
	EventID         uuid.UUID `path:"eventId"`
	RoundCount      int       `query:"roundCount" required:"true" minimum:"0" doc:"Confirmed total Rounds, including those hidden by filters."`
	PlayedGameCount int       `query:"playedGameCount" required:"true" minimum:"0" doc:"Confirmed total Played Games, including those hidden by filters."`
}

type deleteRoundInput struct {
	EventID uuid.UUID `path:"eventId"`
	RoundID uuid.UUID `path:"roundId"`
}
type listEventsInput struct {
	DeckID uuid.UUID `query:"deckId" doc:"Saved personal Deck identity, including archived Decks."`
	Status string    `query:"status" enum:"in_progress,finished"`
	Page   int       `query:"page" default:"1" minimum:"1"`
	Limit  int       `query:"limit" default:"24" minimum:"1" maximum:"100"`
}

func (h *EventHandler) create(ctx context.Context, in createEventInput) (dto.EventSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.EventSummary{}, err
	}
	return h.events.Create(ctx, dto.EventCreateRequest{ProfileID: profileID, CreationKey: in.Body.CreationKey, Name: in.Body.Name, Date: in.Body.Date, DeckID: in.Body.DeckID})
}
func (h *EventHandler) update(ctx context.Context, in updateEventInput) (dto.EventSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.EventSummary{}, err
	}
	return h.events.Update(ctx, dto.EventUpdateRequest{EventLookup: dto.EventLookup{ProfileID: profileID, EventID: in.EventID}, Name: in.Body.Name, Date: in.Body.Date, DeckID: in.Body.DeckID, Version: in.Body.Version, SaveKey: in.Body.SaveKey})
}
func (h *EventHandler) get(ctx context.Context, in getEventInput) (dto.EventSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.EventSummary{}, err
	}
	return h.events.Get(ctx, dto.EventLookup{ProfileID: profileID, EventID: in.EventID})
}
func (h *EventHandler) list(ctx context.Context, in listEventsInput) ([]dto.EventSummary, dto.PaginationMeta, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return nil, dto.PaginationMeta{}, err
	}
	return h.events.List(ctx, dto.EventListRequest{ProfileID: profileID, Page: in.Page, Limit: in.Limit, DeckID: in.DeckID, Status: in.Status})
}

type RoundBody struct {
	OpponentNameOverride string   `json:"opponentNameOverride,omitempty" maxLength:"200"`
	OpponentKeyPokemon   []string `json:"opponentKeyPokemon,omitempty" maxItems:"100" doc:"Exact printed Pokémon names. Omit for an unknown Deck."`
	FirstPlayer          string   `json:"firstPlayer,omitempty" enum:"owner,opponent,unknown"`
	Notes                string   `json:"notes,omitempty" maxLength:"10000"`
	Result               string   `json:"result,omitempty" enum:"win,loss,double_loss" doc:"Double Loss is only valid in BO1. BO3 requires two wins and no unfinished games."`
}

func (b RoundBody) toRequest(profileID, eventID uuid.UUID) dto.RoundRequest {
	return dto.RoundRequest{EventLookup: dto.EventLookup{ProfileID: profileID, EventID: eventID}, OpponentNameOverride: b.OpponentNameOverride, OpponentKeyPokemon: b.OpponentKeyPokemon, FirstPlayer: b.FirstPlayer, Notes: b.Notes, Result: b.Result}
}

type createRoundInput struct {
	EventID uuid.UUID `path:"eventId"`
	Body    struct {
		RoundBody
		CreationKey uuid.UUID `json:"creationKey" required:"true"`
	}
}
type addPlayedGameInput struct {
	EventID uuid.UUID `path:"eventId"`
	RoundID uuid.UUID `path:"roundId"`
	Body    struct {
		CreationKey uuid.UUID `json:"creationKey" required:"true"`
		Version     int       `json:"version" required:"true" minimum:"1"`
	}
}

func (h *EventHandler) addPlayedGame(ctx context.Context, in addPlayedGameInput) (dto.AddPlayedGameResult, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.AddPlayedGameResult{}, err
	}
	return h.events.AddPlayedGame(ctx, dto.AddPlayedGameRequest{RoundLookup: dto.RoundLookup{EventLookup: dto.EventLookup{ProfileID: profileID, EventID: in.EventID}, RoundID: in.RoundID}, CreationKey: in.Body.CreationKey, Version: in.Body.Version})
}

type deletePlayedGameInput struct {
	EventID uuid.UUID `path:"eventId"`
	RoundID uuid.UUID `path:"roundId"`
	GameID  uuid.UUID `path:"gameId"`
	Version int       `query:"version" required:"true" minimum:"1"`
}

func (h *EventHandler) deletePlayedGame(ctx context.Context, in deletePlayedGameInput) (dto.RoundSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.RoundSummary{}, err
	}
	return h.events.DeletePlayedGame(ctx, dto.DeletePlayedGameRequest{RoundLookup: dto.RoundLookup{EventLookup: dto.EventLookup{ProfileID: profileID, EventID: in.EventID}, RoundID: in.RoundID}, GameID: in.GameID, Version: in.Version})
}

type updateRoundInput struct {
	EventID uuid.UUID `path:"eventId"`
	RoundID uuid.UUID `path:"roundId"`
	Body    struct {
		RoundBody
		GameID  *uuid.UUID `json:"gameId,omitempty" doc:"Defaults to the first Played Game."`
		Version int        `json:"version" required:"true" minimum:"1"`
	}
}

func (h *EventHandler) createRound(ctx context.Context, in createRoundInput) (dto.RoundSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.RoundSummary{}, err
	}
	return h.events.CreateRound(ctx, dto.RoundCreateRequest{RoundRequest: in.Body.toRequest(profileID, in.EventID), CreationKey: in.Body.CreationKey})
}
func (h *EventHandler) updateRound(ctx context.Context, in updateRoundInput) (dto.RoundSummary, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.RoundSummary{}, err
	}
	return h.events.UpdateRound(ctx, dto.RoundUpdateRequest{RoundRequest: in.Body.toRequest(profileID, in.EventID), RoundID: in.RoundID, GameID: in.Body.GameID, Version: in.Body.Version})
}

func (h *EventHandler) deleteRound(ctx context.Context, in deleteRoundInput) error {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return err
	}
	return h.events.DeleteRound(ctx, dto.RoundLookup{EventLookup: dto.EventLookup{ProfileID: profileID, EventID: in.EventID}, RoundID: in.RoundID})
}

func (h *EventHandler) delete(ctx context.Context, in deleteEventInput) error {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return err
	}
	return h.events.Delete(ctx, dto.EventDeleteRequest{EventLookup: dto.EventLookup{ProfileID: profileID, EventID: in.EventID}, RoundCount: in.RoundCount, PlayedGameCount: in.PlayedGameCount})
}
func (h *EventHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{
		endpoint.New(endpoint.Endpoint[deletePlayedGameInput, dto.RoundSummary]{OperationID: "delete-played-game", Method: http.MethodDelete, Path: "/events/{eventId}/rounds/{roundId}/games/{gameId}", Summary: "Delete a Played Game and renumber later games", Tags: []string{"events"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.deletePlayedGame}),
		endpoint.New(endpoint.Endpoint[addPlayedGameInput, dto.AddPlayedGameResult]{OperationID: "add-played-game", Method: http.MethodPost, Path: "/events/{eventId}/rounds/{roundId}/games", Summary: "Append a blank Played Game to a Round", Tags: []string{"events"}, SuccessCode: http.StatusCreated, Secured: true, HandlerFunc: h.addPlayedGame}),
		endpoint.NewNoBody(endpoint.NoBodyEndpoint[deleteEventInput]{OperationID: "delete-event", Method: http.MethodDelete, Path: "/events/{eventId}", Summary: "Delete an owned Event, all its Rounds and Played Games", Tags: []string{"events"}, Secured: true, HandlerFunc: h.delete}),
		endpoint.NewNoBody(endpoint.NoBodyEndpoint[deleteRoundInput]{OperationID: "delete-round", Method: http.MethodDelete, Path: "/events/{eventId}/rounds/{roundId}", Summary: "Delete an owned Round and its Played Games, then renumber later Rounds", Tags: []string{"events"}, Secured: true, HandlerFunc: h.deleteRound}),
		endpoint.New(endpoint.Endpoint[createRoundInput, dto.RoundSummary]{OperationID: "create-round", Method: http.MethodPost, Path: "/events/{eventId}/rounds", Summary: "Append one BO1 Round to an owned Event", Tags: []string{"events"}, SuccessCode: http.StatusCreated, Secured: true, HandlerFunc: h.createRound}),
		endpoint.New(endpoint.Endpoint[updateRoundInput, dto.RoundSummary]{OperationID: "update-round", Method: http.MethodPut, Path: "/events/{eventId}/rounds/{roundId}", Summary: "Update the opponent and one Played Game of a Round", Tags: []string{"events"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.updateRound}),
		endpoint.NewWithMeta(endpoint.EndpointWithMeta[listEventsInput, []dto.EventSummary, dto.PaginationMeta]{OperationID: "list-events", Method: http.MethodGet, Path: "/events", Summary: "List private Events by newest date and creation time", Tags: []string{"events"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.list}),
		endpoint.New(endpoint.Endpoint[createEventInput, dto.EventSummary]{OperationID: "create-event", Method: http.MethodPost, Path: "/events", Summary: "Create a private Event with a Deck snapshot", Tags: []string{"events"}, SuccessCode: http.StatusCreated, Secured: true, HandlerFunc: h.create}),
		endpoint.New(endpoint.Endpoint[updateEventInput, dto.EventSummary]{OperationID: "update-event", Method: http.MethodPut, Path: "/events/{eventId}", Summary: "Correct an owned Event's name, date and Deck", Tags: []string{"events"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.update}),
		endpoint.New(endpoint.Endpoint[getEventInput, dto.EventSummary]{OperationID: "get-event", Method: http.MethodGet, Path: "/events/{eventId}", Summary: "Get an owned Event and its Rounds", Tags: []string{"events"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.get}),
	}
}
