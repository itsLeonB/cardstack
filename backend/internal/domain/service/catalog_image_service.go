package service

import (
	"context"
	"errors"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
)

// CardImageHost shares source validation and immutable keys with manual hosting.
type CardImageHost interface {
	FetchCardImage(context.Context, entity.Card) (dto.SourceCardImage, error)
	StoreCardImage(context.Context, dto.SourceCardImage) error
}

type CatalogImageService struct {
	tx    crud.Transactor
	cards crud.Repository[entity.Card]
	host  CardImageHost
}

func NewCatalogImageService(tx crud.Transactor, cards crud.Repository[entity.Card], host CardImageHost) *CatalogImageService {
	return &CatalogImageService{tx, cards, host}
}

// Refresh checks current source content; CardImageService protects concurrent Admin edits.
func (s *CatalogImageService) Refresh(ctx context.Context) error {
	cards, err := s.cards.FindAll(ctx, crud.Specification[entity.Card]{})
	if err != nil {
		return err
	}
	var failures error
	for i, card := range cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		if card.SourceImageURL == "" {
			continue
		}
		result, err := NewCardImageService(s.tx, s.cards, s.host).Refresh(ctx, dto.CardImageRefresh{CardID: card.ID})
		if err != nil {
			failures = errors.Join(failures, err)
			logger.Errorf("[%d/%d] card image failed", i+1, len(cards))
			continue
		}
		logger.Infof("[%d/%d] Card %s: %s", i+1, len(cards), card.ID, result.State)
	}
	return failures
}
