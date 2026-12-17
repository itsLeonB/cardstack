package provider

import (
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
)

func ProvideCatalogWorkerSettings() config.CatalogWorker { return config.Global.CatalogWorker }

func ProvideCatalogRunService(ds *DataSources, settings config.CatalogWorker, match service.MatchSettings) service.CatalogRunService {
	return service.NewCatalogRunService(crud.NewTransactor(ds.Gorm), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](ds.Gorm)), catalogrunner.NewClient(settings.URL, settings.Token), match.Model)
}
