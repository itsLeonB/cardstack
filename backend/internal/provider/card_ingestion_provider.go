package provider

import (
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
)

func ProvideCardIngestionService(ds *DataSources, store objectstore.ObjectStore, images mapper.ImageHost) service.CardIngestionService {
	return service.NewCardIngestionService(crud.NewTransactor(ds.Gorm), crud.NewRepository[entity.ExpansionSet](ds.Gorm), repository.NewCardRepository(crud.NewRepository[entity.Card](ds.Gorm)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](ds.Gorm)), pokemonasia.NewCardImageReader(pokemonasia.DefaultRequestInterval), crud.NewRepository[entity.CardEmbedding](ds.Gorm), store, images)
}
