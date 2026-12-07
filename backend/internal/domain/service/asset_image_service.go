package service

import (
	"context"

	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
)

// AssetImageService is the upload and pre-sizing contract shared by manual tools and catalog runs.
type AssetImageService interface {
	HostSeries(context.Context, dto.SeriesImageRequest) (string, error)
	PresizeCover(context.Context, dto.SetCoverRequest) (string, error)
}

type assetImageService struct {
	store  objectstore.ObjectStore
	resize func(context.Context, []byte) ([]byte, error)
}

func NewAssetImageService(store objectstore.ObjectStore, resize func(context.Context, []byte) ([]byte, error)) AssetImageService {
	return &assetImageService{store, resize}
}

func SeriesLogoKey(code string, content []byte) string {
	sum := sha256.Sum256(content)
	return fmt.Sprintf("series/%s.%s.webp", code, hex.EncodeToString(sum[:4]))
}

func SetCoverKey(id string, content []byte) string {
	sum := sha256.Sum256(content)
	return fmt.Sprintf("expansion-sets/%s.%s.webp", id, hex.EncodeToString(sum[:4]))
}

func (s *assetImageService) HostSeries(ctx context.Context, req dto.SeriesImageRequest) (string, error) {
	key := SeriesLogoKey(req.Code, req.Content)
	if key == req.ImageKey {
		return key, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := s.store.Put(ctx, key, "image/webp", req.Content); err != nil {
		return "", &apperr.CatalogPartialError{Err: err}
	}
	return key, nil
}

func (s *assetImageService) PresizeCover(ctx context.Context, req dto.SetCoverRequest) (string, error) {
	if req.CoverKey != "" {
		return req.CoverKey, nil
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	original, err := s.store.Get(ctx, req.ImageKey)
	if err != nil {
		return "", &apperr.CatalogPartialError{Err: err}
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	cover, err := s.resize(ctx, original)
	if err != nil {
		return "", err
	}
	key := SetCoverKey(req.ID.String(), cover)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := s.store.Put(ctx, key, "image/webp", cover); err != nil {
		return "", &apperr.CatalogPartialError{Err: err}
	}
	return key, nil
}
