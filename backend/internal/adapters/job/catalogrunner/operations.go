package catalogrunner

import (
	"context"

	"errors"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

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
func Operations(ctx context.Context, db *gorm.DB, store objectstore.ObjectStore, pages tcgcollector.PageSource, asiaRequestInterval time.Duration) ([]Step, error) {
	source := pokemonasia.NewIngester(db, store, asiaRequestInterval)
	collector := tcgcollector.NewIngester(db, store, pages)
	embedder, err := embeddingadapter.NewGeminiBatchEmbedder(ctx, config.Global.APIKey, config.Global.Model)
	if err != nil {
		return nil, err
	}
	embeddings := service.NewEmbeddingService(repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](db)), embedder, embeddingadapter.NewHTTPImageFetcher(), mapper.NewImageHost(config.Global.BaseURL), config.Global.Model)
	images := service.NewCatalogImageService(crud.NewTransactor(db), repository.NewCardRepository(crud.NewRepository[entity.Card](db)), source, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db)))
	assets := service.NewCatalogAssetService(crud.NewTransactor(db), crud.NewRepository[entity.Series](db), crud.NewRepository[entity.ExpansionSet](db), service.NewAssetImageService(store, imagetool.Resize), source)
	identity := service.NewCardIngestionService(crud.NewTransactor(db), crud.NewRepository[entity.ExpansionSet](db), repository.NewCardRepository(crud.NewRepository[entity.Card](db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db)), pokemonasia.NewCardImageReader(asiaRequestInterval), crud.NewRepository[entity.CardEmbedding](db), store, mapper.NewImageHost(config.Global.BaseURL))
	ingestion := service.NewCardIngestionRunService(identity, []service.CardDiscoverySource{{Source: entity.SourcePokemonAsia, Discover: source.Discover}, {Source: entity.SourceTCGCollector, Discover: collector.Discover}}, images)
	steps := []Step{
		{Name: entity.CatalogIngest, ResumeFrom: "ingest-collector", Ingest: ingestion.RepairFirst},
		{Name: entity.CatalogHostImages, Run: func(ctx context.Context) error {
			return errors.Join(source.HostSetLogos(ctx), images.Refresh(ctx))
		}},
		{Name: entity.CatalogHostAssets, Run: assets.Host},
	}
	return append(steps, EmbeddingSteps(embeddings)...), nil
}

// EmbeddingSteps keeps execution and the returned provider evidence together.
func EmbeddingSteps(embeddings service.EmbeddingService) []Step {
	return []Step{
		{Name: entity.CatalogSubmitEmbeddings, RunReport: func(ctx context.Context) ([]entity.CatalogOperationReport, error) {
			summary, err := embeddings.SubmitCatalog(ctx, dto.SubmitCatalogRequest{})
			evidence := []entity.CatalogOperationReport{mapper.ToCatalogSubmissionReport(summary, time.Now().UTC())}
			if err != nil {
				return evidence, err
			}
			if summary.Failed > 0 {
				return evidence, &apperr.CatalogPartialError{Err: ungerr.Unknown("Some embedding inputs could not be prepared")}
			}
			return evidence, nil
		}},
		{Name: entity.CatalogCollectEmbeddings, RunReport: func(ctx context.Context) ([]entity.CatalogOperationReport, error) {
			var evidence []entity.CatalogOperationReport
			for {
				summary, err := embeddings.CollectBatches(ctx)
				evidence = append(evidence, mapper.ToCatalogCollectionReport(summary, time.Now().UTC()))
				if err != nil {
					return evidence, err
				}
				if summary.Failed > 0 || summary.FailedBatches > 0 {
					return evidence, ungerr.Unknown("Embedding collection has failures; known jobs and successful vectors were kept")
				}
				if summary.Running == 0 {
					return evidence, nil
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
					return evidence, ctx.Err()
				case <-timer.C:
				}
			}
		}},
	}
}
