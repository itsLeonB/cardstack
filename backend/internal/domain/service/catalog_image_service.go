package service

import (
	"context"
	"errors"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
)

// CardImageHost shares source validation and immutable keys with manual hosting.
type CardImageHost interface {
	FetchCardImage(context.Context, entity.Card) (dto.SourceCardImage, error)
	StoreCardImage(context.Context, dto.SourceCardImage) error
}

type CatalogImageService struct {
	tx      crud.Transactor
	cards   crud.Repository[entity.Card]
	host    CardImageHost
	sources crud.Repository[entity.CardSourceRecord]
}

func NewCatalogImageService(tx crud.Transactor, cards crud.Repository[entity.Card], host CardImageHost, sources crud.Repository[entity.CardSourceRecord]) *CatalogImageService {
	return &CatalogImageService{tx, cards, host, sources}
}

// Refresh checks current source content; CardImageService protects concurrent Admin edits.
func (s *CatalogImageService) Refresh(ctx context.Context) error {
	cards, err := repository.NewCardRepository(s.cards).ListImageIDs(ctx)
	if err != nil {
		return err
	}
	var failures error
	for i, card := range cards {
		if err := ctx.Err(); err != nil {
			return err
		}
		result, err := NewCardImageService(s.tx, s.cards, s.host, s.sources).Refresh(ctx, dto.CardImageRefresh{CardID: card.ID})
		if err != nil {
			failures = errors.Join(failures, err)
			logger.Errorf("[%d/%d] card image failed", i+1, len(cards))
			continue
		}
		logger.Infof("[%d/%d] Card %s: %s", i+1, len(cards), card.ID, result.State)
	}
	return failures
}
