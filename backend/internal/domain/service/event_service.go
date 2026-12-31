package service

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type EventService interface {
	DeletePlayedGame(context.Context, dto.DeletePlayedGameRequest) (dto.RoundSummary, error)
	AddPlayedGame(context.Context, dto.AddPlayedGameRequest) (dto.AddPlayedGameResult, error)
	Delete(context.Context, dto.EventDeleteRequest) error
	DeleteRound(context.Context, dto.RoundLookup) error
	CreateRound(context.Context, dto.RoundCreateRequest) (dto.RoundSummary, error)
	UpdateRound(context.Context, dto.RoundUpdateRequest) (dto.RoundSummary, error)
	Create(context.Context, dto.EventCreateRequest) (dto.EventSummary, error)
	Update(context.Context, dto.EventUpdateRequest) (dto.EventSummary, error)
	Get(context.Context, dto.EventLookup) (dto.EventSummary, error)
	List(context.Context, dto.EventListRequest) ([]dto.EventSummary, dto.PaginationMeta, error)
}
type eventService struct {
	rounds   crud.Repository[entity.EventRound]
	matches  repository.PlayedMatchRepository
	tx       crud.Transactor
	events   repository.EventRepository
	decks    repository.DeckRepository
	profiles crud.Repository[entity.UserProfile]
}

func NewEventService(tx crud.Transactor, events repository.EventRepository, decks repository.DeckRepository, profiles crud.Repository[entity.UserProfile], rounds crud.Repository[entity.EventRound], matches repository.PlayedMatchRepository) EventService {
	return &eventService{tx: tx, events: events, decks: decks, profiles: profiles, rounds: rounds, matches: matches}
}

func (s *eventService) CreateRound(ctx context.Context, req dto.RoundCreateRequest) (dto.RoundSummary, error) {
	req.RoundRequest = normalizeRoundRequest(req.RoundRequest)
	var saved entity.EventRound
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		// Serialize retries and numbering on the same parent, even for an empty Event.
		event, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
		if err != nil {
			return err
		}
		if req.CreationKey == uuid.Nil {
			return apperr.WithCode(ungerr.BadRequestError("creationKey is required"), apperr.CodeMatchInputRejected)
		}
		round := entity.EventRound{EventID: event.ID, CreationKey: req.CreationKey}
		saved, err = s.rounds.FindFirst(ctx, crud.Specification[entity.EventRound]{Model: round})
		if err != nil || !saved.IsZero() {
			return err
		}
		round.Number, err = s.events.NextRoundNumber(ctx, event.ID)
		if err != nil {
			return err
		}
		round.PlayedGame = entity.PlayedGame{FirstPlayer: req.FirstPlayer, Notes: req.Notes, Result: req.Result}
		saved, err = s.saveRound(ctx, round, req.RoundRequest)
		return err
	})
	if err != nil {
		return dto.RoundSummary{}, err
	}
	return mapper.ToRoundSummary(saved), nil
}

func (s *eventService) AddPlayedGame(ctx context.Context, req dto.AddPlayedGameRequest) (dto.AddPlayedGameResult, error) {
	var saved entity.EventRound
	var addedGameID uuid.UUID
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		round, err := s.events.GetOwnedRound(ctx, req.RoundLookup)
		if err != nil {
			return err
		}
		if req.CreationKey == uuid.Nil {
			return apperr.WithCode(ungerr.BadRequestError("creationKey is required"), apperr.CodeMatchInputRejected)
		}
		for _, game := range append([]entity.PlayedGame{round.PlayedGame}, round.ExtraGames...) {
			if game.GameCreationKey == req.CreationKey {
				saved, addedGameID = round, game.GameID
				return nil
			}
		}
		if req.Version != round.Version {
			return ungerr.ConflictError("this round changed; reload it before saving")
		}
		if round.Result == "double_loss" {
			return apperr.WithCode(ungerr.BadRequestError("correct the Double Loss before adding game 2"), apperr.CodeMatchInputRejected)
		}
		if len(round.ExtraGames) == 1 {
			second := round.ExtraGames[0].Result
			split := round.Result == "win" && second == "loss" || round.Result == "loss" && second == "win"
			if !split {
				return apperr.WithCode(ungerr.BadRequestError("game 3 requires one Win and one Loss"), apperr.CodeMatchInputRejected)
			}
		}
		if len(round.ExtraGames) == 2 {
			return apperr.WithCode(ungerr.BadRequestError("a round can have at most three games"), apperr.CodeMatchInputRejected)
		}
		addedGameID = uuid.New()
		round.ExtraGames = append(round.ExtraGames, entity.PlayedGame{GameID: addedGameID, GameCreationKey: req.CreationKey, FirstPlayer: "unknown"})
		saved, err = s.writeRound(ctx, round)
		return err
	})
	if err != nil {
		return dto.AddPlayedGameResult{}, err
	}
	return dto.AddPlayedGameResult{RoundSummary: mapper.ToRoundSummary(saved), AddedGameID: addedGameID}, nil
}

func (s *eventService) DeletePlayedGame(ctx context.Context, req dto.DeletePlayedGameRequest) (dto.RoundSummary, error) {
	var saved entity.EventRound
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		round, err := s.events.GetOwnedRound(ctx, req.RoundLookup)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(round.ExtraGames, func(g entity.PlayedGame) bool { return g.GameID == req.GameID })
		if i < 0 && round.GameID != req.GameID {
			return ungerr.NotFoundError("played game not found")
		}
		if round.Version != req.Version {
			return ungerr.ConflictError("this round changed; reload it before saving")
		}
		if len(round.ExtraGames) == 0 {
			return apperr.WithCode(ungerr.BadRequestError("a round must keep at least one game"), apperr.CodeMatchInputRejected)
		}
		if i < 0 {
			round.PlayedGame = round.ExtraGames[0]
			i = 0
		}
		round.ExtraGames = slices.Delete(round.ExtraGames, i, i+1)
		saved, err = s.writeRound(ctx, round)
		return err
	})
	if err != nil {
		return dto.RoundSummary{}, err
	}
	return mapper.ToRoundSummary(saved), nil
}

func (s *eventService) UpdateRound(ctx context.Context, req dto.RoundUpdateRequest) (dto.RoundSummary, error) {
	req.RoundRequest = normalizeRoundRequest(req.RoundRequest)
	var saved entity.EventRound
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		round, err := s.events.GetOwnedRound(ctx, dto.RoundLookup{EventLookup: req.EventLookup, RoundID: req.RoundID})
		if err != nil {
			return err
		}
		game := &round.PlayedGame
		if req.GameID != nil && *req.GameID != round.GameID {
			i := slices.IndexFunc(round.ExtraGames, func(g entity.PlayedGame) bool { return g.GameID == *req.GameID })
			if i < 0 {
				return ungerr.NotFoundError("played game not found")
			}
			game = &round.ExtraGames[i]
		}
		if round.Version == req.Version+1 &&
			round.OpponentNameOverride == req.OpponentNameOverride &&
			slices.Equal(round.OpponentKeyPokemon, req.OpponentKeyPokemon) &&
			game.FirstPlayer == req.FirstPlayer && game.Notes == req.Notes && game.Result == req.Result {
			saved = round
			return nil
		}
		if round.Version != req.Version {
			return ungerr.ConflictError("this round changed; reload it before saving")
		}
		if game.Result != "" && req.Result == "" {
			return apperr.WithCode(ungerr.BadRequestError("a finished game needs a result"), apperr.CodeMatchInputRejected)
		}
		if len(round.ExtraGames) > 0 && req.Result == "double_loss" {
			return apperr.WithCode(ungerr.BadRequestError("BO3 games only allow Win or Loss"), apperr.CodeMatchInputRejected)
		}
		game.FirstPlayer, game.Notes, game.Result = req.FirstPlayer, req.Notes, req.Result
		if len(round.ExtraGames) == 2 && round.Result != "" && round.Result == round.ExtraGames[0].Result {
			return apperr.WithCode(ungerr.BadRequestError("this would decide the round in two games; delete game 3 first"), apperr.CodeMatchInputRejected)
		}
		saved, err = s.saveRound(ctx, round, req.RoundRequest)
		return err
	})
	if err != nil {
		return dto.RoundSummary{}, err
	}
	return mapper.ToRoundSummary(saved), nil
}

func normalizeRoundRequest(req dto.RoundRequest) dto.RoundRequest {
	req.OpponentNameOverride = strings.TrimSpace(req.OpponentNameOverride)
	if req.FirstPlayer == "" {
		req.FirstPlayer = "unknown"
	}
	keys := make([]string, 0, len(req.OpponentKeyPokemon))
	for _, name := range req.OpponentKeyPokemon {
		if !slices.Contains(keys, name) {
			keys = append(keys, name)
		}
	}
	req.OpponentKeyPokemon = keys
	return req
}

func roundResult(round entity.EventRound) string {
	if len(round.ExtraGames) == 0 {
		return round.Result
	}
	second := round.ExtraGames[0].Result
	if round.Result == "" || second == "" {
		return ""
	}
	if round.Result == second {
		return round.Result
	}
	if len(round.ExtraGames) == 2 {
		return round.ExtraGames[1].Result
	}
	return ""
}

func (s *eventService) saveRound(ctx context.Context, round entity.EventRound, req dto.RoundRequest) (entity.EventRound, error) {
	valid := make(map[string]bool, len(req.OpponentKeyPokemon))
	for _, name := range round.OpponentKeyPokemon {
		valid[name] = true
	}
	names, err := s.matches.FindPokemonNames(ctx, req.OpponentKeyPokemon)
	if err != nil {
		return entity.EventRound{}, err
	}
	for _, name := range names {
		valid[name] = true
	}
	for _, name := range req.OpponentKeyPokemon {
		if !valid[name] {
			return entity.EventRound{}, apperr.WithCode(ungerr.BadRequestError("opponent Key Pokémon must be exact published Pokémon catalog names"), apperr.CodeMatchInputRejected)
		}
	}
	round.OpponentKeyPokemon = req.OpponentKeyPokemon
	round.OpponentNameOverride = req.OpponentNameOverride
	return s.writeRound(ctx, round)
}

func (s *eventService) writeRound(ctx context.Context, round entity.EventRound) (entity.EventRound, error) {
	round.RoundResult = roundResult(round)
	round.Version++
	if round.IsZero() {
		round.ExtraGames = []entity.PlayedGame{}
		return s.rounds.Insert(ctx, round)
	}
	return s.rounds.Update(ctx, round)
}

func (s *eventService) Update(ctx context.Context, req dto.EventUpdateRequest) (dto.EventSummary, error) {
	var saved entity.Event
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		event, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
		if err != nil {
			return err
		}
		name, date, err := parseEventDetails(req.Name, req.Date)
		if err != nil {
			return err
		}
		if req.SaveKey == uuid.Nil {
			return apperr.WithCode(ungerr.BadRequestError("saveKey is required"), apperr.CodeMatchInputRejected)
		}
		alreadySaved := event.SaveKey == req.SaveKey && event.Version == req.Version+1 && event.Name == name && event.Date.Equal(date) &&
			(req.DeckID == uuid.Nil || event.DeckID == req.DeckID)
		if !alreadySaved {
			if event.Version != req.Version {
				return ungerr.ConflictError("this event changed; reload it before saving")
			}
			event.Name, event.Date = name, date
			if req.DeckID != uuid.Nil {
				if err := s.recordDeck(ctx, &event, req.DeckID); err != nil {
					return err
				}
			}
			event.Version++
			event.SaveKey = req.SaveKey
			if _, err := s.events.Update(ctx, event); err != nil {
				return err
			}
		}
		saved, err = s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, false)
		return err
	})
	if err != nil {
		return dto.EventSummary{}, err
	}
	return mapper.ToEventSummary(saved), nil
}

func parseEventDetails(rawName, rawDate string) (string, time.Time, error) {
	name := strings.TrimSpace(rawName)
	date, err := time.Parse(time.DateOnly, rawDate)
	if err != nil || date.Year() == 0 || name == "" {
		return "", time.Time{}, apperr.WithCode(ungerr.BadRequestError("event name and date (YYYY-MM-DD) are required"), apperr.CodeMatchInputRejected)
	}
	return name, date, nil
}

// recordDeck copies the owned Deck's current details onto the Event.
func (s *eventService) recordDeck(ctx context.Context, event *entity.Event, deckID uuid.UUID) error {
	// Lock before reading the Key Pokémon so an edit cannot split the snapshot.
	if _, err := s.decks.GetOwnedDeck(ctx, event.ProfileID, deckID, true); err != nil {
		return err
	}
	deck, err := s.decks.GetOwnedDeck(ctx, event.ProfileID, deckID, false)
	if err != nil {
		return err
	}
	if deck.Archived {
		return apperr.WithCode(ungerr.BadRequestError("restore this Deck before selecting it for an Event"), apperr.CodeMatchInputRejected)
	}
	snapshot := mapper.ToDeckSummary(deck, nil)
	event.DeckID, event.DeckNameOverride, event.DeckDisplayName = deck.ID, snapshot.NameOverride, snapshot.DisplayName
	event.DeckKeyPokemon = ezutil.MapSlice(snapshot.KeyPokemon, func(k dto.DeckKeyPokemon) string { return k.Name })
	return nil
}
func (s *eventService) Create(ctx context.Context, req dto.EventCreateRequest) (dto.EventSummary, error) {
	var saved entity.Event
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if req.ProfileID == uuid.Nil {
			return ungerr.NotFoundError("profile not found")
		}
		if req.CreationKey == uuid.Nil {
			return apperr.WithCode(ungerr.BadRequestError("creationKey is required"), apperr.CodeMatchInputRejected)
		}
		profile, err := s.profiles.FindFirst(ctx, crud.Specification[entity.UserProfile]{Model: entity.UserProfile{BaseEntity: crud.BaseEntity{ID: req.ProfileID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if profile.IsZero() {
			return ungerr.NotFoundError("profile not found")
		}
		key := entity.Event{ProfileID: req.ProfileID, CreationKey: req.CreationKey}
		saved, err = s.events.FindFirst(ctx, crud.Specification[entity.Event]{Model: key, PreloadRelations: []string{"Rounds"}})
		if err != nil || !saved.IsZero() {
			return err
		}
		name, date, err := parseEventDetails(req.Name, req.Date)
		if err != nil {
			return err
		}
		event := entity.Event{ProfileID: req.ProfileID, CreationKey: req.CreationKey, Name: name, Date: date, Version: 1}
		if err := s.recordDeck(ctx, &event, req.DeckID); err != nil {
			return err
		}
		saved, err = s.events.Insert(ctx, event)
		return err
	})
	if err != nil {
		return dto.EventSummary{}, err
	}
	return mapper.ToEventSummary(saved), nil
}
func (s *eventService) Get(ctx context.Context, req dto.EventLookup) (dto.EventSummary, error) {
	e, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, false)
	if err != nil {
		return dto.EventSummary{}, err
	}
	return mapper.ToEventSummary(e), nil
}
func (s *eventService) List(ctx context.Context, req dto.EventListRequest) ([]dto.EventSummary, dto.PaginationMeta, error) {
	page, limit := normalizePagination(req.Page, req.Limit)
	meta := dto.PaginationMeta{Page: page, Limit: limit}
	if req.ProfileID == uuid.Nil {
		return []dto.EventSummary{}, meta, nil
	}
	var events []entity.Event
	err := s.decks.WithReadSnapshot(ctx, func(ctx context.Context) error {
		var err error
		req.Page, req.Limit = page, limit
		events, meta.Total, err = s.events.FindPage(ctx, req)
		return err
	})
	if err != nil {
		return nil, meta, err
	}
	return ezutil.MapSlice(events, mapper.ToEventSummary), meta, nil
}

func (s *eventService) DeleteRound(ctx context.Context, req dto.RoundLookup) error {
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		round, err := s.events.GetOwnedRound(ctx, req)
		if err != nil {
			return err
		}
		if err := s.rounds.Delete(ctx, round); err != nil {
			return err
		}
		remaining, err := s.rounds.FindAll(ctx, crud.Specification[entity.EventRound]{Model: entity.EventRound{EventID: round.EventID}})
		if err != nil {
			return err
		}
		// Update in ascending order to leave each unique number free for the next Round.
		slices.SortFunc(remaining, func(a, b entity.EventRound) int { return cmp.Compare(a.Number, b.Number) })
		for i, round := range remaining {
			if round.Number == i+1 {
				continue
			}
			round.Number = i + 1
			if _, err := s.rounds.Update(ctx, round); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *eventService) Delete(ctx context.Context, req dto.EventDeleteRequest) error {
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		event, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
		if err != nil {
			return err
		}
		rounds, err := s.rounds.FindAll(ctx, crud.Specification[entity.EventRound]{Model: entity.EventRound{EventID: event.ID}})
		if err != nil {
			return err
		}
		gameCount := len(rounds)
		for _, round := range rounds {
			gameCount += len(round.ExtraGames)
		}
		if req.RoundCount != len(rounds) || req.PlayedGameCount != gameCount {
			return ungerr.ConflictError("this event changed; review the counts and confirm deletion again")
		}
		return s.events.Delete(ctx, event)
	})
}
