package service

import (
	"context"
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

const stalePlayedMatchMessage = "this match changed in another tab; reload it before saving"

type PlayedMatchService interface {
	List(context.Context, dto.PlayedMatchListRequest) ([]dto.PlayedMatchSummary, dto.PaginationMeta, error)
	Finish(context.Context, dto.PlayedMatchFinishRequest) (dto.PlayedMatchSummary, error)
	Update(context.Context, dto.PlayedMatchRequest) (dto.PlayedMatchSummary, error)
	Create(context.Context, dto.PlayedMatchCreateRequest) (dto.PlayedMatchSummary, error)
	Get(context.Context, dto.PlayedMatchLookup) (dto.PlayedMatchSummary, error)
}

type playedMatchService struct {
	tx       crud.Transactor
	repo     repository.PlayedMatchRepository
	decks    repository.DeckRepository
	profiles crud.Repository[entity.UserProfile]
}

func NewPlayedMatchService(tx crud.Transactor, repo repository.PlayedMatchRepository, decks repository.DeckRepository, profiles crud.Repository[entity.UserProfile]) PlayedMatchService {
	return &playedMatchService{tx: tx, repo: repo, decks: decks, profiles: profiles}
}

func (s *playedMatchService) Create(ctx context.Context, req dto.PlayedMatchCreateRequest) (dto.PlayedMatchSummary, error) {
	return s.save(ctx, req, false)
}

func (s *playedMatchService) Update(ctx context.Context, req dto.PlayedMatchRequest) (dto.PlayedMatchSummary, error) {
	return s.save(ctx, dto.PlayedMatchCreateRequest{PlayedMatchRequest: req}, true)
}

func (s *playedMatchService) save(ctx context.Context, req dto.PlayedMatchCreateRequest, update bool) (dto.PlayedMatchSummary, error) {
	var saved entity.PlayedMatch
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		if req.ProfileID == uuid.Nil {
			return ungerr.NotFoundError("match not found")
		}
		m := entity.PlayedMatch{ProfileID: req.ProfileID, CreationKey: req.CreationKey, Version: 1}
		if !update {
			if req.CreationKey == "" {
				return apperr.WithCode(ungerr.BadRequestError("creationKey is required"), apperr.CodeMatchInputRejected)
			}
			// Lock the owner before lookup so concurrent retries cannot both insert.
			profile, err := s.profiles.FindFirst(ctx, crud.Specification[entity.UserProfile]{Model: entity.UserProfile{BaseEntity: crud.BaseEntity{ID: req.ProfileID}}, ForUpdate: true})
			if err != nil {
				return err
			}
			if profile.IsZero() {
				return ungerr.NotFoundError("match not found")
			}
			saved, err = s.repo.FindFirst(ctx, crud.Specification[entity.PlayedMatch]{Model: entity.PlayedMatch{ProfileID: req.ProfileID, CreationKey: req.CreationKey}})
			if err != nil || !saved.IsZero() {
				return err
			}
		}
		if update {
			var err error
			m, err = s.repo.GetOwnedMatch(ctx, req.ProfileID, req.ID, true)
			if err != nil {
				return err
			}
			if m.Version != req.Version {
				return ungerr.ConflictError(stalePlayedMatchMessage)
			}
			if m.Result != "" {
				return ungerr.ConflictError("finished matches are read-only")
			}
		}
		if m.DeckID != req.DeckID || !update {
			// Lock the Deck before reading its names so a concurrent edit cannot split the snapshot.
			deck, err := s.decks.GetOwnedDeck(ctx, req.ProfileID, req.DeckID, true)
			if err != nil {
				return err
			}
			deck, err = s.decks.GetOwnedDeck(ctx, req.ProfileID, deck.ID, false)
			if err != nil {
				return err
			}
			snapshot := mapper.ToDeckSummary(deck, nil)
			m.DeckID, m.DeckNameOverride, m.DeckDisplayName = deck.ID, snapshot.NameOverride, snapshot.DisplayName
			m.DeckKeyPokemon = ezutil.MapSlice(snapshot.KeyPokemon, func(k dto.DeckKeyPokemon) string { return k.Name })
		}
		date := time.Now().UTC()
		if req.PlayedDate != "" {
			var err error
			date, err = time.Parse(time.DateOnly, req.PlayedDate)
			if err != nil {
				return apperr.WithCode(ungerr.BadRequestError("playedDate must be YYYY-MM-DD"), apperr.CodeMatchInputRejected)
			}
		}
		first := req.FirstPlayer
		if first == "" {
			first = "unknown"
		}
		if first != "unknown" && first != "owner" && first != "opponent" {
			return apperr.WithCode(ungerr.BadRequestError("invalid first player"), apperr.CodeMatchInputRejected)
		}
		valid := make(map[string]bool, len(req.OpponentKeyPokemon))
		for _, name := range m.OpponentKeyPokemon {
			valid[name] = true
		}
		newNames := make([]string, 0, len(req.OpponentKeyPokemon))
		for _, name := range req.OpponentKeyPokemon {
			if !valid[name] {
				newNames = append(newNames, name)
			}
		}
		names, err := s.repo.FindPokemonNames(ctx, newNames)
		if err != nil {
			return err
		}
		for _, name := range names {
			valid[name] = true
		}
		keys := make([]string, 0, len(req.OpponentKeyPokemon))
		seen := make(map[string]bool, len(req.OpponentKeyPokemon))
		for _, name := range req.OpponentKeyPokemon {
			if !valid[name] {
				return apperr.WithCode(ungerr.BadRequestError("opponent Key Pokémon must be exact published Pokémon catalog names"), apperr.CodeMatchInputRejected)
			}
			if !seen[name] {
				keys = append(keys, name)
				seen[name] = true
			}
		}
		m.PlayedDate, m.EventName, m.FirstPlayer, m.Notes = date, strings.TrimSpace(req.EventName), first, req.Notes
		m.OpponentNameOverride, m.OpponentKeyPokemon = strings.TrimSpace(req.OpponentNameOverride), keys
		if update {
			m.Version++
			saved, err = s.repo.Update(ctx, m)
		} else {
			saved, err = s.repo.Insert(ctx, m)
		}
		return err
	})
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return mapper.ToPlayedMatchSummary(saved), nil
}

func (s *playedMatchService) Get(ctx context.Context, req dto.PlayedMatchLookup) (dto.PlayedMatchSummary, error) {
	m, err := s.repo.GetOwnedMatch(ctx, req.ProfileID, req.ID, false)
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return mapper.ToPlayedMatchSummary(m), nil
}

func (s *playedMatchService) List(ctx context.Context, req dto.PlayedMatchListRequest) ([]dto.PlayedMatchSummary, dto.PaginationMeta, error) {
	page, limit := normalizePagination(req.Page, req.Limit)
	meta := dto.PaginationMeta{Page: page, Limit: limit}
	if req.ProfileID == uuid.Nil {
		return []dto.PlayedMatchSummary{}, meta, nil
	}
	matches, total, err := s.repo.FindPage(ctx, req.ProfileID, page, limit)
	if err != nil {
		return nil, meta, err
	}
	meta.Total = total
	return ezutil.MapSlice(matches, mapper.ToPlayedMatchSummary), meta, nil
}

func (s *playedMatchService) Finish(ctx context.Context, req dto.PlayedMatchFinishRequest) (dto.PlayedMatchSummary, error) {
	var saved entity.PlayedMatch
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		m, err := s.repo.GetOwnedMatch(ctx, req.ProfileID, req.ID, true)
		if err != nil {
			return err
		}
		if m.Version != req.Version {
			return ungerr.ConflictError(stalePlayedMatchMessage)
		}
		if m.Result != "" {
			return ungerr.ConflictError("finished matches are read-only")
		}
		if req.Result != "win" && req.Result != "loss" && req.Result != "double_loss" {
			return ungerr.BadRequestError("select win, loss or double_loss to finish")
		}
		m.Version++
		m.Result = req.Result
		if req.Notes != nil {
			m.Notes = *req.Notes
		}
		saved, err = s.repo.Update(ctx, m)
		return err
	})
	if err != nil {
		return dto.PlayedMatchSummary{}, err
	}
	return mapper.ToPlayedMatchSummary(saved), nil
}
