package service

import (
	"context"
	"errors"

	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
)

// CardImageService shares freshness policy with manual hosting, without starting workflows.
type CardImageService interface {
	Refresh(context.Context, dto.CardImageRefresh) (dto.CardImageResult, error)
}
type cardImageService struct {
	tx      crud.Transactor
	cards   crud.Repository[entity.Card]
	host    CardImageHost
	sources repository.CardSourceRepository
}

func NewCardImageService(tx crud.Transactor, cards crud.Repository[entity.Card], host CardImageHost, sources repository.CardSourceRepository) CardImageService {
	return &cardImageService{tx, cards, host, sources}
}
func (s *cardImageService) Refresh(ctx context.Context, req dto.CardImageRefresh) (dto.CardImageResult, error) {
	if req.CardID == uuid.Nil {
		return dto.CardImageResult{State: "skipped", Warning: "Card is no longer available."}, nil
	}
	records, err := s.sources.ListForCard(ctx, req.CardID)
	if err != nil {
		return dto.CardImageResult{}, err
	}
	// Admin image maintenance is independent of routine source eligibility.
	for _, record := range records {
		if record.RoutineWork() == "final" && !record.Card.ImageUploadPending && record.Card.UpdatedBy != entity.SourceAdmin {
			return dto.CardImageResult{State: "skipped", Warning: "Final Card; saved validation and hosting proof reused.", ImageVersion: record.Card.ImageVersion}, nil
		}
	}
	spec := crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: req.CardID}}}
	card, err := s.cards.FindFirst(ctx, spec)
	if err != nil {
		return dto.CardImageResult{}, err
	}
	if card.ImageUploadPending && card.ImageUploadExpiresAt != nil && !card.ImageUploadExpiresAt.After(time.Now()) {
		err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
			spec.ForUpdate = true
			current, err := s.cards.FindFirst(ctx, spec)
			if err != nil {
				return err
			}
			// Recheck under the lock so an older expiry cannot clear a newer upload.
			if current.ImageUploadPending && current.ImageUploadExpiresAt != nil && !current.ImageUploadExpiresAt.After(time.Now()) {
				current.ImageUploadPending, current.ImageUploadExpiresAt = false, nil
				// Staging bytes may have changed without confirmation; expiry cannot make them trusted again.
				if current.ImageKey == cardImageKey(current.ID) {
					current.ImageKey, current.ImageVersion = "", ""
				}
				if _, err := s.cards.Update(ctx, current); err != nil {
					return err
				}
				// Compare the stored timestamp, which Postgres rounds to microseconds.
				current, err = s.cards.FindFirst(ctx, spec)
			}
			card = current
			return err
		})
		if err != nil {
			return dto.CardImageResult{}, err
		}
	}
	out := dto.CardImageResult{State: "skipped", Warning: "Upstream content is unchanged.", ImageVersion: card.ImageVersion, UpstreamVersion: card.UpstreamImageVersion}
	if card.IsZero() {
		out.Warning = "Card or upstream image is no longer available."
		return out, nil
	}
	if card.ImageUploadPending {
		out.State, out.Warning = "warning", "Admin image upload is pending; the current image was preserved."
		return out, nil
	}
	records, err = s.sources.FindAll(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{CardID: &card.ID}})
	if err != nil {
		return out, err
	}
	if len(records) > 0 {
		return s.refreshSources(ctx, dto.CardSourceImagesRefresh{Card: card, Records: records, Source: req.Source})
	}
	if card.SourceImageURL == "" {
		out.MissingImage = card.ImageKey == ""
		if out.MissingImage {
			out.State, out.Warning = "warning", "No upstream or hosted image is available."
		}
		return out, nil
	}
	image, err := s.host.FetchCardImage(ctx, card)
	if err != nil {
		var imageErr *objectstore.ImageError
		if errors.As(err, &imageErr) && imageErr.Permanent {
			out.State, out.Warning = "warning", "No usable upstream image; the current image was preserved."
			out.MissingImage = true
			return out, nil
		}
		recordImageTransfer(ctx, "Download failures")
		return out, &apperr.CatalogPartialError{Err: err}
	}
	out.UpstreamVersion = image.Version
	var observed entity.Card
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		spec.ForUpdate = true
		current, err := s.cards.FindFirst(ctx, spec)
		if err != nil {
			return err
		}
		if current.IsZero() || !current.UpdatedAt.Equal(card.UpdatedAt) || current.ImageEditRevision != card.ImageEditRevision || current.ImageVersion != card.ImageVersion || current.UpdatedBy != card.UpdatedBy || current.SourceImageURL != card.SourceImageURL || current.ImageUploadPending {
			out.State, out.Warning, out.ImageVersion = "warning", "Card changed during image work; the later edit was preserved.", current.ImageVersion
			return nil
		}
		if current.UpdatedBy == entity.SourceAdmin && current.UpstreamImageVersion == "" {
			out.State, out.Warning = "warning", "Upstream baseline saved; the Admin image remains protected."
			current.PendingImageVersion = ""
		} else if current.UpstreamImageVersion == "" && current.ImageKey != "" {
			current.PendingImageVersion = ""
			out.Warning = "Upstream baseline saved; the existing hosted image was preserved."
		} else if current.UpstreamImageVersion != image.Version || (current.ImageKey == "" && current.UpdatedBy != entity.SourceAdmin) {
			current.PendingImageVersion = image.Version
		}
		current.UpstreamImageVersion, current.UpstreamImageURL = image.Version, card.SourceImageURL
		if current.ImageVersion == image.Version && current.ImageKey != "" {
			current.PendingImageVersion = ""
		}
		if current.UpstreamImageVersion == card.UpstreamImageVersion && current.UpstreamImageURL == card.UpstreamImageURL && current.PendingImageVersion == card.PendingImageVersion {
			observed = current
			return nil
		}
		observed, err = s.cards.Update(ctx, current)
		return err
	})
	if err != nil || observed.IsZero() || observed.PendingImageVersion == "" {
		return out, err
	}
	// Immutable keys keep a delayed PUT from changing either an Admin or source photo.
	if err := s.host.StoreCardImage(ctx, image); err != nil {
		recordImageTransfer(ctx, "Upload failures")
		return out, &apperr.CatalogPartialError{Err: err}
	}
	hosted := false
	err = s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		current, err := s.cards.FindFirst(ctx, spec)
		if err != nil {
			return err
		}
		if current.IsZero() || current.ImageEditRevision != observed.ImageEditRevision || current.ImageVersion != observed.ImageVersion || current.UpdatedBy != observed.UpdatedBy || current.SourceImageURL != observed.SourceImageURL || current.ImageUploadPending || current.PendingImageVersion != image.Version {
			out.State, out.Warning, out.ImageVersion = "warning", "Card changed during image work; the later edit was preserved.", current.ImageVersion
			return nil
		}
		current.ImageKey, current.ImageVersion, current.PendingImageVersion = image.Key, image.Version, ""
		_, err = s.cards.Update(ctx, current)
		hosted = err == nil
		return err
	})
	if err == nil && hosted {
		out.State, out.ImageVersion, out.Warning = "success", image.Version, "Hosted image version refreshed."
		recordImageTransfer(ctx, "Newly hosted images")
	}
	return out, err
}
