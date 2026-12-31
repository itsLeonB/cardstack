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
	Delete(context.Context, dto.EventLookup) error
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
		saved, err = s.saveRound(ctx, round, req.RoundRequest)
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
		event, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
		if err != nil {
			return err
		}
		if req.RoundID == uuid.Nil {
			return ungerr.NotFoundError("round not found")
		}
		round, err := s.rounds.FindFirst(ctx, crud.Specification[entity.EventRound]{Model: entity.EventRound{BaseEntity: crud.BaseEntity{ID: req.RoundID}, EventID: event.ID}, ForUpdate: true})
		if err != nil {
			return err
		}
		if round.IsZero() {
			return ungerr.NotFoundError("round not found")
		}
		if round.Version == req.Version+1 &&
			round.OpponentNameOverride == req.OpponentNameOverride &&
			slices.Equal(round.OpponentKeyPokemon, req.OpponentKeyPokemon) &&
			round.FirstPlayer == req.FirstPlayer && round.Notes == req.Notes && round.Result == req.Result {
			saved = round
			return nil
		}
		if round.Version != req.Version {
			return ungerr.ConflictError("this round changed; reload it before saving")
		}
		if round.Result != "" && req.Result == "" {
			return apperr.WithCode(ungerr.BadRequestError("a finished round needs a result"), apperr.CodeMatchInputRejected)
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
	round.FirstPlayer = req.FirstPlayer
	round.Notes, round.Result = req.Notes, req.Result
	round.Version++
	if round.IsZero() {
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
		event, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
		if err != nil {
			return err
		}
		if req.RoundID == uuid.Nil {
			return ungerr.NotFoundError("round not found")
		}
		round, err := s.rounds.FindFirst(ctx, crud.Specification[entity.EventRound]{Model: entity.EventRound{BaseEntity: crud.BaseEntity{ID: req.RoundID}, EventID: event.ID}})
		if err != nil {
			return err
		}
		if round.IsZero() {
			return ungerr.NotFoundError("round not found")
		}
		if err := s.rounds.Delete(ctx, round); err != nil {
			return err
		}
		remaining, err := s.rounds.FindAll(ctx, crud.Specification[entity.EventRound]{Model: entity.EventRound{EventID: event.ID}})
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

func (s *eventService) Delete(ctx context.Context, req dto.EventLookup) error {
	return s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		event, err := s.events.GetOwnedEvent(ctx, req.ProfileID, req.EventID, true)
		if err != nil {
			return err
		}
		return s.events.Delete(ctx, event)
	})
}
