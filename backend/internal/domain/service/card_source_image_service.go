package service

import (
	"context"
	"errors"
	"sort"

	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
)

func (s *cardImageService) refreshSources(ctx context.Context, card entity.Card, records []entity.CardSourceRecord, source string) (dto.CardImageResult, error) {
	out := dto.CardImageResult{State: "warning", Warning: "No usable linked source image; the current image was preserved.", ImageVersion: card.ImageVersion}
	// Source names sort Asia before Collector; IDs make same-source choices stable.
	sort.Slice(records, func(i, j int) bool {
		if records[i].Source != records[j].Source {
			return records[i].Source == entity.SourcePokemonAsia
		}
		return records[i].UpstreamID < records[j].UpstreamID
	})
	var failures error
	for _, record := range records {
		if source != "" && record.Source != source {
			continue
		}
		if record.HoldReason() != "" || record.AcceptedExpansionSetID == nil || *record.AcceptedExpansionSetID != card.ExpansionSetID || record.ExpansionSetID != card.ExpansionSetID || !equivalentSourceNumber(record.Number, record.AcceptedNumber) {
			continue
		}
		image := dto.SourceCardImage{Key: record.HostedImageKey, Version: record.HostedImageVersion}
		hosted := record.ImageState == "hosted" && image.Key != "" && image.Version != "" && image.Version == record.ValidatedImageVersion
		if !hosted {
			state := "missing"
			var err error
			if record.ImageURL != "" {
				candidate := card
				candidate.SourceImageURL = record.ImageURL
				image, err = s.host.FetchCardImage(ctx, candidate)
				state = "validated"
				if err == nil && image.Source != record.Source {
					err = &objectstore.ImageError{Message: "image origin does not match its source record", Permanent: true, State: "invalid"}
				}
				if err != nil {
					state = "fetch-failed"
					var imageErr *objectstore.ImageError
					if errors.As(err, &imageErr) && imageErr.State != "" {
						state = imageErr.State
					}
					if state == "fetch-failed" {
						failures = errors.Join(failures, err)
					}
				}
			}
			saved, unchanged, saveErr := s.saveSourceImage(ctx, card, record, image, state, false)
			if saveErr != nil {
				return out, errors.Join(failures, saveErr)
			}
			if !unchanged {
				out.Warning = "Card or source changed during image work; the later edit was preserved."
				return out, failures
			}
			record = saved
			if state != "validated" {
				continue
			}
		}
		if card.UpdatedBy == entity.SourceAdmin {
			out.Warning = "Source readiness saved; the Admin image remains protected."
			return out, failures
		}
		if !hosted {
			if err := s.host.StoreCardImage(ctx, image); err != nil {
				return out, errors.Join(failures, err)
			}
		}
		_, unchanged, err := s.saveSourceImage(ctx, card, record, image, "hosted", true)
		if err != nil {
			return out, errors.Join(failures, err)
		}
		if !unchanged {
			out.Warning = "Card or source changed during image work; the later edit was preserved."
			return out, failures
		}
		out.State, out.Warning, out.ImageVersion, out.UpstreamVersion = "success", "Linked source image hosted.", image.Version, image.Version
		return out, failures
	}
	return out, failures
}

// Lock source before Card, as ingestion does. No network work holds either lock.
func (s *cardImageService) saveSourceImage(ctx context.Context, card entity.Card, record entity.CardSourceRecord, image dto.SourceCardImage, state string, hosted bool) (entity.CardSourceRecord, bool, error) {
	var saved entity.CardSourceRecord
	unchanged := false
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		currentSource, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: record.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		current, err := s.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: card.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if currentSource.IsZero() || !currentSource.UpdatedAt.Equal(record.UpdatedAt) || currentSource.CardID == nil || *currentSource.CardID != card.ID || currentSource.ImageURL != record.ImageURL || currentSource.HoldReason() != "" || current.IsZero() || !current.UpdatedAt.Equal(card.UpdatedAt) || current.ImageEditRevision != card.ImageEditRevision || current.ImageVersion != card.ImageVersion || current.ImageKey != card.ImageKey || current.ImageUploadPending {
			return nil
		}
		currentSource.ImageState = state
		if state == "validated" {
			currentSource.ValidatedImageVersion = image.Version
		}
		if hosted {
			if currentSource.ValidatedImageVersion == "" || currentSource.ValidatedImageVersion != image.Version {
				return nil
			}
			currentSource.HostedImageKey, currentSource.HostedImageVersion = image.Key, image.Version
			current.ImageKey, current.ImageVersion = image.Key, image.Version
			current.UpstreamImageURL, current.UpstreamImageVersion, current.PendingImageVersion = record.ImageURL, image.Version, ""
			if _, err := s.cards.Update(ctx, current); err != nil {
				return err
			}
		}
		if _, err := s.sources.Update(ctx, currentSource); err != nil {
			return err
		}
		// Read the timestamp rounded by Postgres before a delayed-write comparison.
		saved, err = s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: record.ID}}})
		unchanged = err == nil
		return err
	})
	return saved, unchanged, err
}
