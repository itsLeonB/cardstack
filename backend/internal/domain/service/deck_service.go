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
	Create(context.Context, dto.DeckRequest) (dto.DeckSummary, error)
	Update(context.Context, dto.DeckRequest) (dto.DeckSummary, error)
	Get(context.Context, dto.DeckLookup) (dto.DeckSummary, error)
	List(context.Context, dto.DeckLookup) ([]dto.DeckSummary, error)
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
			if !ok {
				return ungerr.BadRequestError("Key Pokémon must be published Pokémon catalog cards")
			}
			if !seen[name] {
				names = append(names, name)
				seen[name] = true
			}
		}
		deck.NameOverride = strings.TrimSpace(req.NameOverride)
		deck.KeyPokemonNames = names
		var saved entity.Deck
		if update {
			saved, err = s.repo.Update(ctx, deck)
		} else {
			saved, err = s.repo.Insert(ctx, deck)
		}
		if err != nil {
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
	deck, err := s.repo.GetOwnedDeck(ctx, req.ProfileID, req.ID, false)
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return s.summarize(ctx, deck)
}

func (s *deckService) List(ctx context.Context, req dto.DeckLookup) ([]dto.DeckSummary, error) {
	if req.ProfileID == uuid.Nil {
		return []dto.DeckSummary{}, nil
	}
	decks, err := s.repo.FindAll(ctx, crud.Specification[entity.Deck]{Model: entity.Deck{ProfileID: req.ProfileID}})
	if err != nil {
		return nil, err
	}
	names := make([]string, 0)
	for _, deck := range decks {
		names = append(names, deck.KeyPokemonNames...)
	}
	cards, err := s.repo.FindRepresentatives(ctx, names)
	if err != nil {
		return nil, err
	}
	return ezutil.MapSlice(decks, func(deck entity.Deck) dto.DeckSummary {
		return mapper.ToDeckSummary(s.images, deck, cards)
	}), nil
}

func (s *deckService) summarize(ctx context.Context, deck entity.Deck) (dto.DeckSummary, error) {
	cards, err := s.repo.FindRepresentatives(ctx, deck.KeyPokemonNames)
	if err != nil {
		return dto.DeckSummary{}, err
	}
	return mapper.ToDeckSummary(s.images, deck, cards), nil
}

func (s *deckService) SearchPokemon(ctx context.Context, req dto.DeckPokemonSearch) ([]dto.CardSummary, dto.PaginationMeta, error) {
	cards, total, err := s.repo.SearchPokemon(ctx, req.Search, req.Page, req.Limit)
	if err != nil {
		return nil, dto.PaginationMeta{}, err
	}
	return ezutil.MapSlice(cards, func(card entity.Card) dto.CardSummary { return mapper.ToEntityCardSummary(s.images, card) }), dto.PaginationMeta{Total: total, Page: req.Page, Limit: req.Limit}, nil
}
