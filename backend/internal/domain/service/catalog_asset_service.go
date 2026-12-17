package service

import (
	"context"
	"errors"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/assets"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
)

type SetCoverHost interface {
	HostExpansionSetCover(context.Context, entity.ExpansionSet) (string, error)
}

type CatalogAssetService struct {
	tx     crud.Transactor
	series crud.Repository[entity.Series]
	sets   crud.Repository[entity.ExpansionSet]
	images AssetImageService
	source SetCoverHost
}

func NewCatalogAssetService(tx crud.Transactor, series crud.Repository[entity.Series], sets crud.Repository[entity.ExpansionSet], images AssetImageService, source SetCoverHost) *CatalogAssetService {
	return &CatalogAssetService{tx, series, sets, images, source}
}

func (s *CatalogAssetService) Host(ctx context.Context) error {
	series, err := s.series.FindAll(ctx, crud.Specification[entity.Series]{})
	if err != nil {
		return err
	}
	sets, err := s.sets.FindAll(ctx, crud.Specification[entity.ExpansionSet]{})
	if err != nil {
		return err
	}
	var failures error
	host := func(id uuid.UUID, operation func(context.Context, uuid.UUID) (bool, error)) error {
		var operationErr error
		err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error { _, operationErr = operation(ctx, id); return nil })
		return errors.Join(err, operationErr)
	}
	catalogprogress.Record(ctx, "Host Series logos", 0, new(int64(len(series))), "Series")
	for i, row := range series {
		if err := ctx.Err(); err != nil {
			return err
		}
		operationErr := host(row.ID, s.hostSeries)
		failures = errors.Join(failures, operationErr)
		if operationErr != nil && !apperr.IsCatalogPartial(operationErr) {
			return failures
		}
		catalogprogress.Record(ctx, "Host Series logos", int64(i+1), new(int64(len(series))), "Series")
		logger.Infof("[%d/%d] series %s checked", i+1, len(series), row.Code)
	}
	catalogprogress.Record(ctx, "Host Expansion Set covers", 0, new(int64(len(sets))), "Expansion Sets")
	for i, row := range sets {
		if err := ctx.Err(); err != nil {
			return err
		}
		operationErr := host(row.ID, s.hostCover)
		failures = errors.Join(failures, operationErr)
		if operationErr != nil && !apperr.IsCatalogPartial(operationErr) {
			return failures
		}
		catalogprogress.Record(ctx, "Host Expansion Set covers", int64(i+1), new(int64(len(sets))), "Expansion Sets")
		logger.Infof("[%d/%d] set %s cover checked", i+1, len(sets), row.Code)
	}
	return failures
}

func (s *CatalogAssetService) hostSeries(ctx context.Context, id uuid.UUID) (bool, error) {
	row, err := s.series.FindFirst(ctx, crud.Specification[entity.Series]{Model: entity.Series{BaseEntity: crud.BaseEntity{ID: id}}, ForUpdate: true})
	if err != nil {
		return false, err
	}
	if row.IsZero() {
		return false, nil
	}
	// Only committed codes are eligible; never turn a catalog code into an arbitrary filesystem path.
	content, err := assets.Series.ReadFile("series/" + row.Code + ".webp")
	if err != nil {
		return false, nil
	}
	if row.ImageKey == SeriesLogoKey(row.Code, content) {
		return false, nil
	}
	key, err := s.images.HostSeries(ctx, dto.SeriesImageRequest{Code: row.Code, Content: content, ImageKey: row.ImageKey})
	if err != nil {
		return true, err
	}
	row.ImageKey = key
	if _, err := s.series.Update(ctx, row); err != nil {
		return false, err
	}
	return true, nil
}

func (s *CatalogAssetService) hostCover(ctx context.Context, id uuid.UUID) (bool, error) {
	row, err := s.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: id}}, ForUpdate: true})
	if err != nil {
		return false, err
	}
	if row.IsZero() || row.CoverKey != "" || (row.ImageKey == "" && (row.SourceImageURL == "" || row.UpdatedBy != entity.SourcePokemonAsia)) {
		return false, nil
	}
	if row.ImageKey == "" {
		key, err := s.source.HostExpansionSetCover(ctx, row)
		if err != nil {
			return true, err
		}
		row.ImageKey = key
		// Keep successful original hosting even if pre-sizing fails below.
		if _, err := s.sets.Update(ctx, row); err != nil {
			return false, err
		}
	}
	key, err := s.images.PresizeCover(ctx, dto.SetCoverRequest{ID: row.ID, ImageKey: row.ImageKey, CoverKey: row.CoverKey})
	if err != nil {
		return true, err
	}
	row.CoverKey = key
	if _, err := s.sets.Update(ctx, row); err != nil {
		return false, err
	}
	return true, nil
}
