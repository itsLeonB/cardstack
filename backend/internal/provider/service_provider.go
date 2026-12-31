package provider

import (
	"context"

	"github.com/google/wire"
	coreservice "github.com/itsLeonB/cardstack/backend/internal/adapters/core/service"
	embeddingadapter "github.com/itsLeonB/cardstack/backend/internal/adapters/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/auth"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	catalogrepository "github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

// ServiceSet is the wire provider set for the top-level Services.
var ServiceSet = wire.NewSet(ProvideImageHost, ProvideUserService, ProvideAdoptByEmail, ProvideCatalogService, ProvideDeckService, ProvidePlayedMatchService, ProvideEventService, ProvideCollectionService, ProvideSharedCollectionService, ProvideSharedWishlistService, ProvideSharedInventoryService, ProvideInventoryService, ProvideBinderService, ProvideBinderSlotService, ProvideImageEmbedder, ProvideMatchSettings, ProvideMatchService, ProvideAdminSetService, ProvideObjectStore, ProvideCardAdminService, ProvideCardMergeService, ProvideScanPhotoStore, ProvideScanPhotoService, ProvideScanFeedbackService, ProvideScanReviewService, ProvideWishlistService, ProvideTradeService, ProvideCatalogWorkerSettings, ProvideCatalogRunService, ProvideCardIngestionService, ProvideServices)

type Services struct {
	Event            service.EventService
	PlayedMatch      service.PlayedMatchService
	Deck             service.DeckService
	Health           service.HealthService
	Verifier         auth.TokenVerifier
	Users            service.UserService
	Catalog          service.CatalogService
	Collection       service.CollectionService
	SharedCollection service.SharedCollectionService
	SharedWishlist   service.SharedWishlistService
	SharedInventory  service.SharedInventoryService
	Inventory        service.InventoryService
	Binder           service.BinderService
	BinderSlot       service.BinderSlotService
	Match            service.MatchService
	AdminSets        service.AdminSetService
	CardAdmin        service.CardAdminService
	CardMerge        service.CardMergeService
	CardIngestion    service.CardIngestionService
	ScanPhoto        service.ScanPhotoService
	ScanFeedback     service.ScanFeedbackService
	ScanReview       service.ScanReviewService
	Wishlist         service.WishlistService
	Trades           service.TradeService
	CatalogRuns      service.CatalogRunService
}

// ProvideUserService builds the user service over ds's DB. It's a separate
// provider (rather than being built inline in ProvideServices, like Health
// is) because it needs a DataSources — ProvideServices otherwise takes only
// already-built, DB-free dependencies so cmd/genspec can call it without a DB
// (see ProvideServices's own doc comment).
func ProvideUserService(ds *DataSources, users catalogrepository.UserRepository, cache service.IdentityCache, adopt service.AdoptByEmail) service.UserService {
	return service.NewUserService(crud.NewTransactor(ds.Gorm), users, crud.NewRepository[entity.UserProfile](ds.Gorm), cache, adopt)
}

// ProvideAdoptByEmail turns sign-in adoption on in a preview and nowhere else.
func ProvideAdoptByEmail() service.AdoptByEmail {
	return config.Global.Env == config.PreviewAppEnv
}

// ProvideImageHost builds the host that turns hosted-image keys into public
// addresses from IMAGE_BASE_URL (docs/adr/0016). An unset base address yields
// empty image addresses, never source addresses.
func ProvideImageHost() mapper.ImageHost {
	return mapper.NewImageHost(config.Global.BaseURL)
}

// ProvideCatalogService builds the catalog service over ds's DB. It's a
// separate provider (rather than being built inline in ProvideServices,
// like Health is) because it needs a DataSources to build its repository —
// ProvideServices otherwise takes only already-built, DB-free dependencies
// so cmd/genspec can call it without a DB (see ProvideServices's own doc
// comment).
func ProvideCatalogService(ds *DataSources, images mapper.ImageHost) service.CatalogService {
	return service.NewCatalogService(catalogrepository.NewCatalogRepository(crud.NewRepository[entity.Card](ds.Gorm)), images)
}

func ProvideDeckService(ds *DataSources, images mapper.ImageHost) service.DeckService {
	return service.NewDeckService(crud.NewTransactor(ds.Gorm), catalogrepository.NewDeckRepository(crud.NewRepository[entity.Deck](ds.Gorm)), images)
}

func ProvideEventService(ds *DataSources) service.EventService {
	rounds := crud.NewRepository[entity.EventRound](ds.Gorm)
	return service.NewEventService(crud.NewTransactor(ds.Gorm), catalogrepository.NewEventRepository(crud.NewRepository[entity.Event](ds.Gorm), rounds), catalogrepository.NewDeckRepository(crud.NewRepository[entity.Deck](ds.Gorm)), crud.NewRepository[entity.UserProfile](ds.Gorm), rounds, catalogrepository.NewPlayedMatchRepository(crud.NewRepository[entity.PlayedMatch](ds.Gorm)))
}

func ProvidePlayedMatchService(ds *DataSources) service.PlayedMatchService {
	return service.NewPlayedMatchService(crud.NewTransactor(ds.Gorm), catalogrepository.NewPlayedMatchRepository(crud.NewRepository[entity.PlayedMatch](ds.Gorm)), catalogrepository.NewDeckRepository(crud.NewRepository[entity.Deck](ds.Gorm)), crud.NewRepository[entity.UserProfile](ds.Gorm))
}

// ProvideCollectionService builds the collection service over ds's DB, for
// the same reason ProvideCatalogService is its own provider.
func ProvideCollectionService(ds *DataSources) service.CollectionService {
	return service.NewCollectionService(
		crud.NewTransactor(ds.Gorm),
		catalogrepository.NewCollectionRepository(crud.NewRepository[entity.Collection](ds.Gorm)),
		catalogrepository.NewBinderLayoutRepository(crud.NewRepository[entity.CollectionLayout](ds.Gorm)),
		catalogrepository.NewBinderLeafRepository(crud.NewRepository[entity.BinderLeaf](ds.Gorm)),
	)
}

// ProvideSharedCollectionService builds the shared-link service over ds's DB.
func ProvideSharedCollectionService(ds *DataSources, images mapper.ImageHost) service.SharedCollectionService {
	return service.NewSharedCollectionService(
		crud.NewRepository[entity.UserProfile](ds.Gorm),
		catalogrepository.NewCollectionRepository(crud.NewRepository[entity.Collection](ds.Gorm)),
		catalogrepository.NewCatalogRepository(crud.NewRepository[entity.Card](ds.Gorm)),
		service.NewBinderPageService(
			catalogrepository.NewBinderLayoutRepository(crud.NewRepository[entity.CollectionLayout](ds.Gorm)),
			catalogrepository.NewBinderLeafRepository(crud.NewRepository[entity.BinderLeaf](ds.Gorm)),
			catalogrepository.NewBinderSlotRepository(crud.NewRepository[entity.BinderSlot](ds.Gorm)),
			images,
		),
		images,
	)
}

func ProvideSharedInventoryService(ds *DataSources, inventory service.InventoryService) service.SharedInventoryService {
	return service.NewSharedInventoryService(crud.NewTransactor(ds.Gorm), crud.NewRepository[entity.UserProfile](ds.Gorm), inventory)
}

// ProvideInventoryService builds the inventory service over ds's DB.
func ProvideInventoryService(ds *DataSources, images mapper.ImageHost) service.InventoryService {
	return service.NewInventoryService(
		crud.NewTransactor(ds.Gorm),
		catalogrepository.NewCollectionRepository(crud.NewRepository[entity.Collection](ds.Gorm)),
		catalogrepository.NewBinderLayoutRepository(crud.NewRepository[entity.CollectionLayout](ds.Gorm)),
		catalogrepository.NewBinderSlotRepository(crud.NewRepository[entity.BinderSlot](ds.Gorm)),
		catalogrepository.NewInventoryRepository(crud.NewRepository[entity.InventoryEntry](ds.Gorm)),
		catalogrepository.NewCatalogRepository(crud.NewRepository[entity.Card](ds.Gorm)),
		service.NewCardLookup(catalogrepository.NewCardRepository(crud.NewRepository[entity.Card](ds.Gorm))),
		images,
		ProvideBinderSlotService(ds),
	)
}

// ProvideWishlistService builds the Wishlist service over ds's DB.
func ProvideWishlistService(ds *DataSources, images mapper.ImageHost) service.WishlistService {
	return service.NewWishlistService(
		crud.NewTransactor(ds.Gorm),
		crud.NewRepository[entity.UserProfile](ds.Gorm),
		crud.NewRepository[entity.Wishlist](ds.Gorm),
		catalogrepository.NewWishlistRepository(crud.NewRepository[entity.WishlistItem](ds.Gorm)),
		service.NewCardLookup(catalogrepository.NewCardRepository(crud.NewRepository[entity.Card](ds.Gorm))),
		images,
	)
}

// ProvideTradeService builds the Trade service over ds's DB.
func ProvideTradeService(ds *DataSources, images mapper.ImageHost) service.TradeService {
	return service.NewTradeService(
		crud.NewTransactor(ds.Gorm),
		catalogrepository.NewTradeRepository(crud.NewRepository[entity.Trade](ds.Gorm)),
		catalogrepository.NewCollectionRepository(crud.NewRepository[entity.Collection](ds.Gorm)),
		catalogrepository.NewInventoryRepository(crud.NewRepository[entity.InventoryEntry](ds.Gorm)),
		ProvideInventoryService(ds, images),
		crud.NewRepository[entity.Card](ds.Gorm),
		crud.NewRepository[entity.UserProfile](ds.Gorm),
		images,
	)
}

// ProvideSharedWishlistService builds the shared Wishlist service over ds's DB.
func ProvideSharedWishlistService(ds *DataSources, images mapper.ImageHost) service.SharedWishlistService {
	return service.NewSharedWishlistService(
		crud.NewRepository[entity.UserProfile](ds.Gorm),
		crud.NewRepository[entity.Wishlist](ds.Gorm),
		catalogrepository.NewWishlistRepository(crud.NewRepository[entity.WishlistItem](ds.Gorm)),
		images,
	)
}

// ProvideBinderService builds the binder service over ds's DB.
func ProvideBinderService(ds *DataSources, images mapper.ImageHost) service.BinderService {
	return service.NewBinderService(
		crud.NewTransactor(ds.Gorm),
		catalogrepository.NewCollectionRepository(crud.NewRepository[entity.Collection](ds.Gorm)),
		catalogrepository.NewBinderLayoutRepository(crud.NewRepository[entity.CollectionLayout](ds.Gorm)),
		catalogrepository.NewBinderLeafRepository(crud.NewRepository[entity.BinderLeaf](ds.Gorm)),
		catalogrepository.NewBinderSlotRepository(crud.NewRepository[entity.BinderSlot](ds.Gorm)),
		crud.NewRepository[entity.InventoryEntry](ds.Gorm),
		service.NewBinderPageService(
			catalogrepository.NewBinderLayoutRepository(crud.NewRepository[entity.CollectionLayout](ds.Gorm)),
			catalogrepository.NewBinderLeafRepository(crud.NewRepository[entity.BinderLeaf](ds.Gorm)),
			catalogrepository.NewBinderSlotRepository(crud.NewRepository[entity.BinderSlot](ds.Gorm)),
			images,
		),
		crud.NewRepository[entity.BinderPageInsertion](ds.Gorm),
	)
}

// ProvideBinderSlotService builds the Slot-write service over ds's DB, the
// placement, move and page writes that keep Inventory Entries in step with Slots.
func ProvideBinderSlotService(ds *DataSources) service.BinderSlotService {
	return service.NewBinderSlotService(
		crud.NewTransactor(ds.Gorm),
		catalogrepository.NewCollectionRepository(crud.NewRepository[entity.Collection](ds.Gorm)),
		catalogrepository.NewBinderLayoutRepository(crud.NewRepository[entity.CollectionLayout](ds.Gorm)),
		catalogrepository.NewBinderLeafRepository(crud.NewRepository[entity.BinderLeaf](ds.Gorm)),
		catalogrepository.NewBinderSlotRepository(crud.NewRepository[entity.BinderSlot](ds.Gorm)),
		crud.NewRepository[entity.InventoryEntry](ds.Gorm),
		service.NewCardLookup(catalogrepository.NewCardRepository(crud.NewRepository[entity.Card](ds.Gorm))),
		crud.NewRepository[entity.BinderPageConfirmation](ds.Gorm),
	)
}

// ProvideMatchService builds the scan match service over ds's DB.
func ProvideMatchService(ds *DataSources, images mapper.ImageHost, embedder embedding.ImageEmbedder, settings service.MatchSettings) service.MatchService {
	return service.NewMatchService(
		embedder,
		catalogrepository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](ds.Gorm)),
		catalogrepository.NewMatchRepository(crud.NewRepository[entity.Card](ds.Gorm)),
		images,
		settings,
	)
}

// ProvideAdminSetService builds the Admin's Expansion Set service over ds's DB.
func ProvideAdminSetService(ds *DataSources, images mapper.ImageHost) service.AdminSetService {
	return service.NewAdminSetService(
		crud.NewTransactor(ds.Gorm),
		crud.NewRepository[entity.Series](ds.Gorm),
		crud.NewRepository[entity.ExpansionSet](ds.Gorm),
		crud.NewRepository[entity.Locale](ds.Gorm),
		images,
	)
}

// ProvideMatchSettings reads the model, the confident rule and the empty rule
// from config.
func ProvideMatchSettings() service.MatchSettings {
	return service.MatchSettings{
		Model:          config.Global.Model,
		Threshold:      config.Global.Threshold,
		Margin:         config.Global.Margin,
		EmptyThreshold: config.Global.EmptyThreshold,
		ReprintDelta:   config.Global.ReprintDelta,
	}
}

// ProvideImageEmbedder builds the Gemini embedder the scan match calls. With no
// GEMINI_API_KEY (a preview or CI run) the API still boots and logs an error,
// and every match then fails, so the key is not a boot requirement there.
func ProvideImageEmbedder() (embedding.ImageEmbedder, error) {
	if config.Global.APIKey == "" {
		logger.Error("GEMINI_API_KEY is empty: every scan match will fail")
		return missingKeyEmbedder{}, nil
	}
	return embeddingadapter.NewGeminiImageEmbedder(context.Background(), config.Global.APIKey, config.Global.Model)
}

// missingKeyEmbedder stands in for the embedder when no Gemini key is set.
type missingKeyEmbedder struct{}

func (missingKeyEmbedder) Embed(context.Context, string, []byte) ([]float32, error) {
	return nil, ungerr.Unknownf("embedding image: GEMINI_API_KEY is not set")
}

// ProvideServices takes just the already-built verifier and services (not the
// DB they're ultimately backed by) so cmd/genspec can keep calling this with
// throwaway, DB-free values of its own construction — see cmd/genspec/main.go
// — without this function needing to know or care where they came from.
func ProvideServices(verifier auth.TokenVerifier, users service.UserService, catalog service.CatalogService, collection service.CollectionService, sharedCollection service.SharedCollectionService, sharedWishlist service.SharedWishlistService, sharedInventory service.SharedInventoryService, inventory service.InventoryService, binder service.BinderService, binderSlot service.BinderSlotService, match service.MatchService, adminSets service.AdminSetService, cardAdmin service.CardAdminService, cardMerge service.CardMergeService, scanPhoto service.ScanPhotoService, scanFeedback service.ScanFeedbackService, scanReview service.ScanReviewService, wishlist service.WishlistService, trades service.TradeService, catalogRuns service.CatalogRunService, cardIngestion service.CardIngestionService, decks service.DeckService, playedMatches service.PlayedMatchService, events service.EventService) *Services {
	return &Services{
		Health:           coreservice.NewHealthService(),
		Deck:             decks,
		Event:            events,
		PlayedMatch:      playedMatches,
		Verifier:         verifier,
		Users:            users,
		Catalog:          catalog,
		Collection:       collection,
		SharedCollection: sharedCollection,
		SharedWishlist:   sharedWishlist,
		SharedInventory:  sharedInventory,
		Inventory:        inventory,
		Binder:           binder,
		BinderSlot:       binderSlot,
		Match:            match,
		AdminSets:        adminSets,
		CardAdmin:        cardAdmin,
		CardMerge:        cardMerge,
		CardIngestion:    cardIngestion,
		ScanPhoto:        scanPhoto,
		ScanFeedback:     scanFeedback,
		ScanReview:       scanReview,
		Wishlist:         wishlist,
		Trades:           trades,
		CatalogRuns:      catalogRuns,
	}
}
