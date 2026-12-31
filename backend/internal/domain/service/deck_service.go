package service

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

type DeckService interface {
	SetArchived(context.Context, dto.DeckArchiveRequest) error
	Delete(context.Context, dto.DeckLookup) error
	Create(context.Context, dto.DeckRequest) (dto.DeckSummary, error)
	Update(context.Context, dto.DeckRequest) (dto.DeckSummary, error)
	Get(context.Context, dto.DeckLookup) (dto.DeckSummary, error)
	List(context.Context, dto.DeckListRequest) ([]dto.DeckSummary, dto.PaginationMeta, error)
	SearchPokemon(context.Context, dto.DeckPokemonSearch) ([]dto.CardSummary, dto.PaginationMeta, error)
}

type deckService struct {
	transactor crud.Transactor
	repo       repository.DeckRepository
	images     mapper.ImageHost
}

func NewDeckService(tx crud.Transactor, repo repository.DeckRepository, images mapper.ImageHost) DeckService {
	return &deckService{transactor: tx, repo: repo, images: images}
}

func (s *deckService) SetArchived(ctx context.Context, req dto.DeckArchiveRequest) error {
	return s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		deck, err := s.repo.GetOwnedDeck(ctx, req.ProfileID, req.ID, true)
		if err != nil {
			return err
		}
		deck.Archived = req.Archived
		_, err = s.repo.Update(ctx, deck)
		return err
	})
}

func (s *deckService) Delete(ctx context.Context, req dto.DeckLookup) error {
	return s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		// Event and legacy Match writers lock this Deck before recording a reference.
		deck, err := s.repo.GetOwnedDeck(ctx, req.ProfileID, req.ID, true)
		if err != nil {
			return err
		}
		used, err := s.repo.HasPlayHistory(ctx, deck.ID)
		if err != nil {
			return err
		}
		if used {
			return ungerr.ConflictError("this Deck is used by an Event or legacy Match; archive it instead")
		}
		return s.repo.Delete(ctx, deck)
	})
}

func (s *deckService) Create(ctx context.Context, req dto.DeckRequest) (dto.DeckSummary, error) {
	return s.save(ctx, req, false)
}

func (s *deckService) Update(ctx context.Context, req dto.DeckRequest) (dto.DeckSummary, error) {
	return s.save(ctx, req, true)
}

func (s *deckService) save(ctx context.Context, req dto.DeckRequest, update bool) (dto.DeckSummary, error) {
	var summary dto.DeckSummary
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		if req.ProfileID == uuid.Nil {
			return ungerr.NotFoundError("deck not found")
		}
		deck := entity.Deck{ProfileID: req.ProfileID}
		if update {
			var err error
			deck, err = s.repo.GetOwnedDeck(ctx, req.ProfileID, req.ID, true)
			if err != nil {
				return err
			}
		}
		if len(req.KeyPokemonCardIDs) == 0 {
			return ungerr.BadRequestError("select at least one Key Pokémon")
		}
		cards, err := s.repo.FindPokemon(ctx, req.KeyPokemonCardIDs)
		if err != nil {
			return err
		}
		byID := make(map[uuid.UUID]string, len(cards))
		for _, card := range cards {
			byID[card.ID] = card.Name
		}
		names := make([]string, 0, len(cards))
		seen := make(map[string]bool, len(cards))
		for _, id := range req.KeyPokemonCardIDs {
			name, ok := byID[id]
			if !ok || name == "" {
				return ungerr.BadRequestError("Key Pokémon must be published Pokémon catalog cards")
			}
			if !seen[name] {
				names = append(names, name)
				seen[name] = true
			}
		}
		deck.NameOverride = strings.TrimSpace(req.NameOverride)
		var saved entity.Deck
		if update {
			saved, err = s.repo.Update(ctx, deck)
		} else {
			saved, err = s.repo.Insert(ctx, deck)
		}
		if err != nil {
			return err
		}
		for position, name := range names {
			saved.KeyPokemon = append(saved.KeyPokemon, entity.DeckKeyPokemon{DeckID: saved.ID, Name: name, Position: position})
		}
		if err := s.repo.ReplaceKeyPokemon(ctx, saved.ID, saved.KeyPokemon); err != nil {
			return err
		}
		summary, err = s.summarize(ctx, saved)
		return err
	})
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return summary, nil
}

func (s *deckService) Get(ctx context.Context, req dto.DeckLookup) (dto.DeckSummary, error) {
	var summary dto.DeckSummary
	err := s.repo.WithReadSnapshot(ctx, func(ctx context.Context) error {
		deck, err := s.repo.GetOwnedDeck(ctx, req.ProfileID, req.ID, false)
		if err != nil {
			return err
		}
		summary, err = s.summarize(ctx, deck)
		return err
	})
	return summary, err
}

func (s *deckService) List(ctx context.Context, req dto.DeckListRequest) ([]dto.DeckSummary, dto.PaginationMeta, error) {
	page, limit := normalizePagination(req.Page, req.Limit)
	meta := dto.PaginationMeta{Page: page, Limit: limit}
	summaries := []dto.DeckSummary{}
	if req.ProfileID == uuid.Nil {
		return summaries, meta, nil
	}
	err := s.repo.WithReadSnapshot(ctx, func(ctx context.Context) error {
		decks, total, err := s.repo.FindPage(ctx, req.ProfileID, page, limit, req.IncludeArchived)
		if err != nil {
			return err
		}
		meta.Total = total
		if len(decks) == 0 {
			return nil
		}
		ids := ezutil.MapSlice(decks, func(deck entity.Deck) uuid.UUID { return deck.ID })
		cards, err := s.repo.FindRepresentatives(ctx, ids)
		if err != nil {
			return err
		}
		byName := mapper.ToDeckRepresentatives(s.images, cards)
		summaries = ezutil.MapSlice(decks, func(deck entity.Deck) dto.DeckSummary {
			return mapper.ToDeckSummary(deck, byName)
		})
		return nil
	})
	return summaries, meta, err
}

func (s *deckService) summarize(ctx context.Context, deck entity.Deck) (dto.DeckSummary, error) {
	cards, err := s.repo.FindRepresentatives(ctx, []uuid.UUID{deck.ID})
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return mapper.ToDeckSummary(deck, mapper.ToDeckRepresentatives(s.images, cards)), nil
}

func (s *deckService) SearchPokemon(ctx context.Context, req dto.DeckPokemonSearch) ([]dto.CardSummary, dto.PaginationMeta, error) {
	req.Page, req.Limit = normalizePagination(req.Page, req.Limit)
	cards, total, err := s.repo.SearchPokemon(ctx, req.Search, req.Page, req.Limit)
	if err != nil {
		return nil, dto.PaginationMeta{}, err
	}
	return ezutil.MapSlice(cards, func(card entity.Card) dto.CardSummary { return mapper.ToEntityCardSummary(s.images, card) }), dto.PaginationMeta{Total: total, Page: req.Page, Limit: req.Limit}, nil
}
