package service

import (
	"context"
	"errors"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"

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

// CardImageReader validates source images without hosting them.
type CardImageReader interface {
	FetchCardImage(context.Context, entity.Card) (dto.SourceCardImage, error)
}

type CatalogImageService struct {
	tx      crud.Transactor
	cards   repository.CardRepository
	host    CardImageHost
	sources repository.CardSourceRepository
}

func NewCatalogImageService(tx crud.Transactor, cards repository.CardRepository, host CardImageHost, sources repository.CardSourceRepository) *CatalogImageService {
	return &CatalogImageService{tx, cards, host, sources}
}

func (s *CatalogImageService) CountWithoutHostedImage(ctx context.Context) (int, error) {
	return s.cards.CountWithoutHostedImage(ctx)
}

// Refresh checks current source content; CardImageService protects concurrent Admin edits.
func (s *CatalogImageService) Refresh(ctx context.Context) error {
	result, err := s.Repair(ctx, dto.CatalogImagesRepair{})
	if result.Repaired > 0 || err == nil || apperr.IsCatalogPartial(err) {
		RecordCatalogMediaCount(ctx, entity.CatalogHostImages, "repair-card-images", entity.CatalogReportCount{Name: "Image repairs", Unit: "Cards", Kind: "attempt-change", Value: new(int64(result.Repaired))})
	}
	return err
}

func (s *CatalogImageService) Repair(ctx context.Context, req dto.CatalogImagesRepair) (dto.CatalogImageRepairs, error) {
	defer s.reportImages(ctx)
	for _, name := range []string{"Newly hosted images", "Download failures", "Upload failures"} {
		RecordCatalogMediaCount(ctx, entity.CatalogHostImages, "Card image transfers", entity.CatalogReportCount{Name: name, Unit: "images", Kind: "attempt-change", Value: new(int64(0))})
	}
	var repaired dto.CatalogImageRepairs
	cards := req.Cards
	if cards == nil {
		var err error
		cards, err = s.cards.ListImageIDs(ctx)
		if err != nil {
			return repaired, err
		}
	}
	catalogprogress.Record(ctx, "Host Card images", 0, new(int64(len(cards))), "Cards")
	var failures error
	for i, card := range cards {
		if err := ctx.Err(); err != nil {
			return repaired, err
		}
		result, err := NewCardImageService(s.tx, s.cards, s.host, s.sources).Refresh(ctx, dto.CardImageRefresh{CardID: card.ID})
		catalogprogress.Record(ctx, "Host Card images", int64(i+1), new(int64(len(cards))), "Cards")
		if result.State == "success" {
			repaired.Repaired++
		}
		if result.MissingImage {
			repaired.MissingLegacy++
		}
		if err != nil {
			if !apperr.IsCatalogPartial(err) {
				return repaired, errors.Join(failures, err)
			}
			failures = errors.Join(failures, err)
			logger.Errorf("[%d/%d] card image failed", i+1, len(cards))
			continue
		}
		logger.Infof("[%d/%d] Card %s: %s", i+1, len(cards), card.ID, result.State)
	}
	return repaired, failures
}
