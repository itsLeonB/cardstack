package pokemonasia

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm"
)

// hostMissingBatchSize bounds how many card rows are held in memory at once.
const hostMissingBatchSize = 200

// Include linked Cards with a working fallback so the preferred source can replace it safely.
const hostMissingWhere = "((image_key = '' AND source_image_url <> '') OR EXISTS (SELECT 1 FROM card_source_records s WHERE s.card_id = cards.id AND s.reason = ''))"

// hostMissingImages hosts missing assets and repairs linked Card images without crawling source pages.
// Failed rows keep their working images and remain retryable. setFilter limits the run to one set code.
func (in *Ingester) hostMissingImages(ctx context.Context, setFilter string) (Summary, error) {
	if in.store == nil {
		return Summary{}, errors.New("an object store is required to host images (set R2_ACCOUNT_ID, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY, R2_BUCKET)")
	}
	logger.Infof("hosting missing images (set filter: %q)", setFilter)

	// The hosted counter and failure list accumulate on the Ingester, so the
	// summary reports only what changed during this call.
	hostedBefore := in.imagesHosted.Load()
	in.failuresMu.Lock()
	failuresBefore := len(in.failures)
	in.failuresMu.Unlock()

	sets, err := in.listSets(ctx, setFilter)
	if err != nil {
		return Summary{}, err
	}
	setCodes := make(map[uuid.UUID]string, len(sets))
	setIDs := make([]uuid.UUID, 0, len(sets))
	for i, set := range sets {
		setCodes[set.ID] = set.Code
		setIDs = append(setIDs, set.ID)
		switch {
		case set.ImageKey != "":
			logger.Infof("[%d/%d] set %s: cover already hosted", i+1, len(sets), set.Code)
		case set.SourceImageURL == "":
			logger.Infof("[%d/%d] set %s: no source address, nothing to host", i+1, len(sets), set.Code)
		default:
			in.failuresMu.Lock()
			failedBefore := len(in.failures)
			in.failuresMu.Unlock()
			in.hostSetCover(ctx, set, set.Code)
			in.failuresMu.Lock()
			failed := len(in.failures) > failedBefore
			in.failuresMu.Unlock()
			if failed {
				logger.Warnf("[%d/%d] set %s: cover failed (see the failure above), re-run to retry", i+1, len(sets), set.Code)
			} else {
				logger.Infof("[%d/%d] set %s: cover hosted", i+1, len(sets), set.Code)
			}
		}
	}

	in.hostSetLogos(ctx, sets)

	if err := in.hostMissingCards(ctx, setIDs, setCodes); err != nil {
		return Summary{}, err
	}

	summary := Summary{ImagesHosted: int(in.imagesHosted.Load() - hostedBefore)}
	in.failuresMu.Lock()
	summary.Failures = append([]IngestFailure(nil), in.failures[failuresBefore:]...)
	in.failuresMu.Unlock()
	logger.Infof("hosting finished: %d image(s) hosted, %d failure(s)", summary.ImagesHosted, len(summary.Failures))
	return summary, ctx.Err()
}

func (in *Ingester) HostMissingImages(ctx context.Context, setFilter string) (Summary, error) {
	db, err := in.cards.GetGormInstance(ctx)
	if err != nil {
		return Summary{}, err
	}
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](db))
	var summary Summary
	err = runs.WithManualHosting(ctx, func(ctx context.Context) error {
		var err error
		summary, err = in.hostMissingImages(ctx, setFilter)
		return err
	})
	return summary, err
}

// listSets returns every Expansion Set (or just the one with setFilter's code).
func (in *Ingester) listSets(ctx context.Context, setFilter string) ([]entity.ExpansionSet, error) {
	db, err := in.sets.GetGormInstance(ctx)
	if err != nil {
		return nil, fmt.Errorf("getting database handle: %w", err)
	}
	query := db.WithContext(ctx)
	if setFilter != "" {
		query = query.Where("code = ?", setFilter)
	}
	var sets []entity.ExpansionSet
	if err := query.Order("id").Find(&sets).Error; err != nil {
		return nil, fmt.Errorf("listing expansion sets: %w", err)
	}
	return sets, nil
}

// hostMissingCards hosts the unhosted cards of the given Expansion Sets in id
// order, one batch at a time. The id cursor means a card that fails to host is
// not fetched again within this run.
func (in *Ingester) hostMissingCards(ctx context.Context, setIDs []uuid.UUID, setCodes map[uuid.UUID]string) error {
	if len(setIDs) == 0 {
		return nil
	}
	db, err := in.cards.GetGormInstance(ctx)
	if err != nil {
		return fmt.Errorf("getting database handle: %w", err)
	}

	var total int64
	if err := db.WithContext(ctx).Model(&entity.Card{}).
		Where(hostMissingWhere+" AND expansion_set_id IN ?", setIDs).
		Count(&total).Error; err != nil {
		return ungerr.Wrap(err, "counting cards without a hosted image")
	}
	logger.Infof("%d card(s) to host", total)

	done := 0
	cursor := uuid.Nil
	for ctx.Err() == nil {
		var batch []entity.Card
		err := db.WithContext(ctx).Select("id", "expansion_set_id", "local_id").
			Where(hostMissingWhere+" AND expansion_set_id IN ? AND id > ?", setIDs, cursor).
			Order("id").Limit(hostMissingBatchSize).
			Find(&batch).Error
		if err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return fmt.Errorf("listing cards without a hosted image: %w", err)
		}
		if len(batch) == 0 {
			return nil
		}
		for _, card := range batch {
			in.hostCardImage(ctx, card, setCodes[card.ExpansionSetID], card.LocalID, "")
		}
		cursor = batch[len(batch)-1].ID
		done += len(batch)
		logger.Infof("processed %d/%d card(s)", done, total)
	}
	return nil
}

// HostSetLogos keeps set assets independent of routine Card image selection.
func (in *Ingester) HostSetLogos(ctx context.Context) error {
	if in.store == nil {
		return ungerr.Unknown("An object store is required to host set logos")
	}
	sets, err := in.listSets(ctx, "")
	if err != nil {
		return err
	}
	service.RecordCatalogAsset(ctx, "Expansion Set logos", "")
	before := in.failureCount()
	in.hostSetLogos(ctx, sets)
	in.failuresMu.Lock()
	defer in.failuresMu.Unlock()
	var failures error
	for _, failure := range in.failures[before:] {
		failures = errors.Join(failures, failure.Err)
	}
	return errors.Join(failures, ctx.Err())
}

// hostSetLogos records asset failures in the same summary as Card image work.
func (in *Ingester) hostSetLogos(ctx context.Context, sets []entity.ExpansionSet) {
	for i, set := range sets {
		switch {
		case set.LogoKey != "":
			service.RecordCatalogAsset(ctx, "Expansion Set logos", "Already hosted")
			logger.Infof("[%d/%d] set %s: logo already hosted", i+1, len(sets), set.Code)
		case set.SourceLogoURL == "":
			service.RecordCatalogAsset(ctx, "Expansion Set logos", "Missing")
			logger.Infof("[%d/%d] set %s: no logo address, nothing to host", i+1, len(sets), set.Code)
		default:
			failedBefore := in.failureCount()
			in.hostSetLogo(ctx, set, set.Code)
			if in.failureCount() > failedBefore {
				logger.Warnf("[%d/%d] set %s: logo failed (see the failure above), re-run to retry", i+1, len(sets), set.Code)
			} else {
				logger.Infof("[%d/%d] set %s: logo hosted", i+1, len(sets), set.Code)
			}
		}
	}
}
