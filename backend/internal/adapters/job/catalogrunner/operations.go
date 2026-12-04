package catalogrunner

import (
	"context"
	"time"

	embeddingadapter "github.com/itsLeonB/cardstack/backend/internal/adapters/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/imagetool"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"gorm.io/gorm"
)

// Operations reuses the live-row operations from the manual commands.
func Operations(ctx context.Context, db *gorm.DB, store objectstore.ObjectStore, pages tcgcollector.PageSource) ([]Step, error) {
	source := pokemonasia.NewIngester(db, store)
	collector := tcgcollector.NewIngester(db, pages)
	embedder, err := embeddingadapter.NewGeminiBatchEmbedder(ctx, config.Global.APIKey, config.Global.Model)
	if err != nil {
		return nil, err
	}
	embeddings := service.NewEmbeddingService(repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](db)), embedder, embeddingadapter.NewHTTPImageFetcher(), mapper.NewImageHost(config.Global.BaseURL), config.Global.Model)
	images := service.NewCatalogImageService(crud.NewTransactor(db), crud.NewRepository[entity.Card](db), source, crud.NewRepository[entity.CardSourceRecord](db))
	assets := service.NewCatalogAssetService(crud.NewTransactor(db), crud.NewRepository[entity.Series](db), crud.NewRepository[entity.ExpansionSet](db), service.NewAssetImageService(store, imagetool.Resize), source)
	return []Step{
		{Name: "ingest-asia", Run: func(ctx context.Context) error {
			summary, err := source.Run(ctx, "", "")
			if err != nil {
				return err
			}
			if len(summary.Failures) > 0 {
				return ungerr.Unknown("Asia ingestion has failures; completed rows were kept")
			}
			return ctx.Err()
		}},
		{Name: "ingest-collector", Run: func(ctx context.Context) error {
			report, err := collector.Run(ctx, tcgcollector.Options{Apply: true, Refresh: true})
			if err != nil {
				return err
			}
			if sets, cards := report.Failures(); sets+cards > 0 {
				return ungerr.Unknown("Collector ingestion has failures; completed rows were kept")
			}
			return ctx.Err()
		}},
		{Name: "host-images", Run: func(ctx context.Context) error {
			summary, err := source.HostMissingImages(ctx, "")
			if err != nil {
				return err
			}
			if len(summary.Failures) > 0 {
				return ungerr.Unknown("Image hosting has failures; completed rows were kept")
			}
			return images.Refresh(ctx)
		}},
		{Name: "host-assets", Run: assets.Host},
		{Name: "submit-embeddings", Run: func(ctx context.Context) error {
			summary, err := embeddings.SubmitCatalog(ctx, dto.SubmitCatalogRequest{})
			if err != nil {
				return err
			}
			if summary.Failed > 0 {
				return ungerr.Unknown("Some embedding inputs could not be prepared")
			}
			return nil
		}},
		{Name: "collect-embeddings", Run: func(ctx context.Context) error {
			for {
				summary, err := embeddings.CollectBatches(ctx)
				if err != nil {
					return err
				}
				if summary.Failed > 0 || summary.FailedBatches > 0 {
					return ungerr.Unknown("Embedding collection has failures; known jobs and successful vectors were kept")
				}
				if summary.Running == 0 {
					return nil
				}
				logger.Info("embedding jobs are running; checking in 60 seconds")
				wait := summary.CheckAfter
				if wait <= 0 {
					wait = time.Minute
				}
				timer := time.NewTimer(wait)
				select {
				case <-ctx.Done():
					timer.Stop()
					return ctx.Err()
				case <-timer.C:
				}
			}
		}},
	}, nil
}
