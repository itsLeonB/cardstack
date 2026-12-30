package routes

import (
	"errors"

	"github.com/danielgtaylor/huma/v2"
	authpkg "github.com/itsLeonB/cardstack/backend/internal/adapters/http/auth"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/handler"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/ratelimit"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
	"github.com/itsLeonB/cardstack/backend/internal/provider"
	"github.com/itsLeonB/ungerr"
)

// RegisterRoutes mounts every Huma operation on api. It takes the already
// constructed *provider.Services rather than the full *provider.Providers
// so cmd/genspec can register routes without booting a DB connection.
//
// adminEmails are the Admins (ADMIN_EMAILS). The caller passes none unless the
// R2 settings are also present, and with none the admin routes are not
// registered at all (docs/adr/0019).
func RegisterRoutes(api huma.API, services *provider.Services, limits ratelimit.Limits, adminEmails []string) error {
	healthHandler := handler.NewHealthHandler(services.Health)
	catalogHandler := handler.NewCatalogHandler(services.Catalog)
	profileHandler := handler.NewProfileHandler(services.Users)
	collectionHandler := handler.NewCollectionHandler(services.Collection)
	sharedCollectionHandler := handler.NewSharedCollectionHandler(services.SharedCollection)
	tradeHandler := handler.NewTradeHandler(services.Trades)
	sharedWishlistHandler := handler.NewSharedWishlistHandler(services.SharedWishlist)
	sharedInventoryHandler := handler.NewSharedInventoryHandler(services.SharedInventory)
	inventoryHandler := handler.NewInventoryHandler(services.Inventory)
	wishlistHandler := handler.NewWishlistHandler(services.Wishlist)
	binderHandler := handler.NewBinderHandler(services.Binder, services.BinderSlot)
	binderPlacementHandler := handler.NewBinderPlacementHandler(services.BinderSlot)
	matchHandler := handler.NewMatchHandler(services.Match)
	scanPhotoHandler := handler.NewScanPhotoHandler(services.ScanPhoto)
	scanFeedbackHandler := handler.NewScanFeedbackHandler(services.ScanFeedback)

	// Secured:true only sets OpenAPI metadata. The guard is what decides: a
	// route group either allows Guests or rejects them with 401, and a bad token
	// is a 401 on both.
	guestsAllowed := authpkg.Guard(api, services.Verifier, services.Users, true)
	private := authpkg.Guard(api, services.Verifier, services.Users, false)
	// Name-searchable card lists and facets are the costliest queries, so they
	// get their own tighter buckets.
	perUser := ratelimit.PerUser(api, limits, map[string]*ratelimit.Limiter{
		handler.OpSearchCatalogCards:        limits.Search,
		"search-deck-key-pokemon":           limits.Search,
		handler.OpListCollectionEntries:     limits.Search,
		handler.OpCountCollectionEntries:    limits.Search,
		handler.OpListMasterInventory:       limits.Search,
		handler.OpListWishlist:              limits.Search,
		handler.OpListCatalogFacets:         limits.Facets,
		handler.OpListCollectionFacets:      limits.Facets,
		handler.OpListMasterInventoryFacets: limits.Facets,
		handler.OpListWishlistFacets:        limits.Facets,
	})

	endpoint.RegisterAll(api, healthHandler.Routes())
	// The catalog serves Admins the unpublished sets too (GLOSSARY.md Published),
	// so it flags the caller rather than gating the route.
	endpoint.RegisterAll(api, catalogHandler.Routes(), guestsAllowed, perUser, authpkg.AdminFlag(adminEmails))
	endpoint.RegisterAll(api, profileHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, collectionHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, handler.NewDeckHandler(services.Deck).Routes(), private, perUser)
	endpoint.RegisterAll(api, handler.NewEventHandler(services.Event).Routes(), private, perUser)
	endpoint.RegisterAll(api, handler.NewPlayedMatchHandler(services.PlayedMatch).Routes(), private, perUser)
	// A shared page is read by Guests too, so it is guest-allowed and limited per
	// client address instead of per user (docs/adr/0025).
	// Wishlist routes must be registered before Collection routes to avoid a path
	// collision: /shared/{profileSlug}/wishlist must not be matched as a Collection slug.
	endpoint.RegisterAll(api, sharedInventoryHandler.ReadRoutes(), sharedInventoryHeaders, guestsAllowed, ratelimit.PerIP(api, limits.Shared, limits.Now))
	endpoint.RegisterAll(api, sharedInventoryHandler.Routes(), sharedInventoryHeaders, private, perUser)
	endpoint.RegisterAll(api, sharedWishlistHandler.Routes(), guestsAllowed, ratelimit.PerIP(api, limits.Shared, limits.Now))
	endpoint.RegisterAll(api, sharedCollectionHandler.Routes(), guestsAllowed, ratelimit.PerIP(api, limits.Shared, limits.Now))
	// Trade create and join need the Auth Identity: the private guard answers
	// a Guest 401 there. The read is guest-allowed instead, so a Guest opening
	// a Trade link gets the same not-found as an unknown slug (user story 43),
	// never a 401 that confirms the link.
	endpoint.RegisterAll(api, tradeHandler.ReadRoutes(), guestsAllowed, perUser)
	endpoint.RegisterAll(api, tradeHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, inventoryHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, wishlistHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, binderHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, binderPlacementHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, matchHandler.Routes(), private, perUser)
	endpoint.RegisterAll(api, scanPhotoHandler.Routes(), private, perUser)
	// No perUser: only the upload addresses count against the limit (docs/adr/0022).
	endpoint.RegisterAll(api, scanFeedbackHandler.Routes(), private)
	if err := markDeckNullable(api); err != nil {
		return err
	}
	if err := markBinderNullable(api); err != nil {
		return err
	}

	if len(adminEmails) > 0 {
		// Guests pass Guard so AdminOnly can answer them with the same 404 as a
		// signed-in non-Admin. perUser runs first, so probing is rate-limited.
		adminOnly := authpkg.AdminOnly(api, adminEmails)
		endpoint.RegisterAll(api, handler.NewAdminHandler().Routes(), guestsAllowed, perUser, adminOnly)
		endpoint.RegisterAll(api, handler.NewAdminSetHandler(services.AdminSets).Routes(), guestsAllowed, perUser, adminOnly)
		endpoint.RegisterAll(api, handler.NewAdminCardsHandler(services.CardAdmin, services.CardMerge).Routes(), guestsAllowed, perUser, adminOnly)
		endpoint.RegisterAll(api, handler.NewAdminReviewHandler(services.ScanReview).Routes(), guestsAllowed, perUser, adminOnly)
		endpoint.RegisterAll(api, handler.NewCardSourcesHandler(services.CardIngestion).Routes(), guestsAllowed, perUser, adminOnly)
		endpoint.RegisterAll(api, handler.NewCatalogRunsHandler(services.CatalogRuns).Routes(), guestsAllowed, perUser, adminOnly)
		if err := markCatalogRunNullable(api); err != nil {
			return err
		}
	}

	return nil
}

// Recheck the sharing identity on every read, including after a cached failure.
func sharedInventoryHeaders(ctx huma.Context, next func(huma.Context)) {
	ctx.SetHeader("Cache-Control", "private, no-store")
	ctx.SetHeader("Vary", "Authorization")
	ctx.SetHeader("X-Robots-Tag", "noindex, nofollow")
	next(ctx)
}

// markBinderNullable makes CollectionSummary.binder nullable in the spec. Huma
// rejects `nullable` on a field whose schema is a $ref to an object, so the
// property is patched after registration: oneOf of the BinderLayout ref and
// null, the OpenAPI 3.1 way to say nullable, which generators read as
// BinderLayout | null.
func markBinderNullable(api huma.API) error {
	summary, ok := api.OpenAPI().Components.Schemas.Map()["CollectionSummary"]
	if !ok {
		return errors.New("markBinderNullable: CollectionSummary schema is not registered")
	}
	binder, ok := summary.Properties["binder"]
	if !ok {
		return errors.New("markBinderNullable: CollectionSummary has no binder property")
	}
	summary.Properties["binder"] = &huma.Schema{
		OneOf:       []*huma.Schema{{Ref: binder.Ref}, {Type: "null"}},
		Description: binder.Description,
	}

	return nil
}

func markDeckNullable(api huma.API) error {
	schema, ok := api.OpenAPI().Components.Schemas.Map()["DeckKeyPokemon"]
	if !ok {
		return ungerr.Unknown("deck schema is not registered")
	}
	field, ok := schema.Properties["card"]
	if !ok {
		return ungerr.Unknown("deck card schema is not registered")
	}
	schema.Properties["card"] = &huma.Schema{OneOf: []*huma.Schema{{Ref: field.Ref}, {Type: "null"}}, Description: field.Description}
	return nil
}

// Huma does not make an object $ref nullable when its Go pointer is nil.
func markCatalogRunNullable(api huma.API) error {
	for schemaName, names := range map[string][]string{"CatalogRunView": {"active", "selected"}, "CatalogRun": {"attempt"}, "CatalogStepReport": {"outcomes"}} {
		schema, ok := api.OpenAPI().Components.Schemas.Map()[schemaName]
		if !ok {
			return ungerr.Unknown("Catalog report schema is not registered")
		}
		for _, name := range names {
			field, ok := schema.Properties[name]
			if !ok {
				return ungerr.Unknown("Catalog report property is not registered")
			}
			schema.Properties[name] = &huma.Schema{OneOf: []*huma.Schema{{Ref: field.Ref}, {Type: "null"}}}
		}
	}
	return nil
}
