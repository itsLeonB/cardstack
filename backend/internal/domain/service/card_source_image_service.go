package service

import (
	"context"

	"errors"
	"sort"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
)

func (s *cardImageService) refreshSources(ctx context.Context, req dto.CardSourceImagesRefresh) (dto.CardImageResult, error) {
	card, records, source := req.Card, req.Records, req.Source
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
		hosted := record.ImageState == "hosted" && image.Key != "" && image.Version != "" && image.Version == record.ValidatedImageVersion && card.UpdatedBy != entity.SourceAdmin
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
						recordImageTransfer(ctx, "Download failures")
						failures = errors.Join(failures, &apperr.CatalogPartialError{Err: err})
					}
				}
			}
			saved, saveErr := s.saveSourceImage(ctx, dto.CardSourceImageSave{Card: card, Record: record, Image: image, State: state})
			if saveErr != nil {
				return out, errors.Join(failures, saveErr)
			}
			if !saved.Applied {
				out.Warning = "Card or source changed during image work; the later edit was preserved."
				return out, failures
			}
			card, record = saved.Card, saved.Record
			if state != "validated" {
				// An unavailable replacement cannot downgrade a working image from this source.
				if record.HostedImageKey != "" && record.HostedImageKey == card.ImageKey && record.HostedImageVersion == card.ImageVersion {
					return out, failures
				}
				continue
			}
		}
		if card.UpdatedBy == entity.SourceAdmin && card.PendingImageVersion != image.Version {
			out.Warning = "Source readiness saved; the Admin image remains protected."
			return out, failures
		}
		if !hosted {
			if err := s.host.StoreCardImage(ctx, image); err != nil {
				recordImageTransfer(ctx, "Upload failures")
				return out, errors.Join(failures, &apperr.CatalogPartialError{Err: err})
			}
		}
		saved, err := s.saveSourceImage(ctx, dto.CardSourceImageSave{Card: card, Record: record, Image: image, State: "hosted"})
		if err != nil {
			return out, errors.Join(failures, err)
		}
		if !saved.Applied {
			out.Warning = "Card or source changed during image work; the later edit was preserved."
			return out, failures
		}
		if !hosted {
			recordImageTransfer(ctx, "Newly hosted images")
		}
		out.State, out.Warning, out.ImageVersion, out.UpstreamVersion = "success", "Linked source image hosted.", image.Version, image.Version
		if hosted && req.Card.ImageKey == image.Key && req.Card.ImageVersion == image.Version {
			out.State, out.Warning = "skipped", "Hosted source image retained."
		}
		return out, failures
	}
	return out, failures
}

// Lock source before Card, as ingestion does. No network work holds either lock.
func (s *cardImageService) saveSourceImage(ctx context.Context, req dto.CardSourceImageSave) (dto.CardSourceImageSaved, error) {
	card, record, image := req.Card, req.Record, req.Image
	var saved dto.CardSourceImageSaved
	err := s.tx.WithinTransaction(ctx, func(ctx context.Context) error {
		currentSource, err := s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: record.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		spec := crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: card.ID}}, ForUpdate: true}
		current, err := s.cards.FindFirst(ctx, spec)
		if err != nil {
			return err
		}
		if currentSource.IsZero() || !currentSource.UpdatedAt.Equal(record.UpdatedAt) || currentSource.CardID == nil || *currentSource.CardID != card.ID || currentSource.ImageURL != record.ImageURL || currentSource.HoldReason() != "" || current.IsZero() || !current.UpdatedAt.Equal(card.UpdatedAt) || current.ImageEditRevision != card.ImageEditRevision || current.ImageVersion != card.ImageVersion || current.ImageKey != card.ImageKey || current.ImageUploadPending {
			return nil
		}
		currentSource.ImageState = req.State
		if req.State == "validated" {
			baseline := currentSource.ValidatedImageVersion
			if baseline == "" && current.UpstreamImageURL == record.ImageURL {
				baseline = current.UpstreamImageVersion
			}
			local, err := localImageEvidence(image.Body)
			if err != nil {
				return err
			}
			currentSource.LocalImageVersion, currentSource.LocalImageEvidence = localEvidenceModel+":"+image.Version, local
			currentSource.ValidatedImageVersion = image.Version
			if currentSource.HostedImageVersion == image.Version && currentSource.HostedImageKey != "" {
				currentSource.ImageState = "hosted"
			}
			if current.UpdatedBy == entity.SourceAdmin {
				// A different source is not evidence that this source changed.
				if baseline != "" && baseline != image.Version {
					current.PendingImageVersion = image.Version
				}
			} else {
				current.PendingImageVersion = image.Version
			}
			current.UpstreamImageURL, current.UpstreamImageVersion = record.ImageURL, image.Version
			if current.ImageVersion == image.Version && current.ImageKey != "" {
				current.PendingImageVersion = ""
			}
		}
		if req.State == "hosted" {
			if currentSource.ValidatedImageVersion == "" || currentSource.ValidatedImageVersion != image.Version {
				return nil
			}
			currentSource.HostedImageKey, currentSource.HostedImageVersion = image.Key, image.Version
			current.ImageKey, current.ImageVersion = image.Key, image.Version
			current.UpstreamImageURL, current.UpstreamImageVersion, current.PendingImageVersion = record.ImageURL, image.Version, ""
		}
		if current.ImageKey != card.ImageKey || current.ImageVersion != card.ImageVersion || current.UpstreamImageURL != card.UpstreamImageURL || current.UpstreamImageVersion != card.UpstreamImageVersion || current.PendingImageVersion != card.PendingImageVersion {
			if _, err := s.cards.Update(ctx, current); err != nil {
				return err
			}
		}
		if _, err := s.sources.Update(ctx, currentSource); err != nil {
			return err
		}
		// Read timestamps rounded by Postgres before a delayed-write comparison.
		saved.Record, err = s.sources.FindFirst(ctx, crud.Specification[entity.CardSourceRecord]{Model: entity.CardSourceRecord{BaseEntity: crud.BaseEntity{ID: record.ID}}})
		if err != nil {
			return err
		}
		saved.Card, err = s.cards.FindFirst(ctx, spec)
		saved.Applied = err == nil
		return err
	})
	return saved, err
}
