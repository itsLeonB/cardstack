package handler

import (
	"context"
	"net/http"

	authpkg "github.com/itsLeonB/cardstack/backend/internal/adapters/http/auth"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
)

type SharedInventoryHandler struct {
	sharedSvc service.SharedInventoryService
}

func NewSharedInventoryHandler(sharedSvc service.SharedInventoryService) *SharedInventoryHandler {
	return &SharedInventoryHandler{sharedSvc: sharedSvc}
}

type inventoryShareInput struct{}

type sharedInventoryInput struct {
	ProfileSlug   string `path:"profileSlug" doc:"The owner's profile Slug."`
	InventorySlug string `path:"inventorySlug" doc:"The current inventory sharing identity."`
}

type sharedInventoryEntriesInput struct {
	ProfileSlug   string `path:"profileSlug" doc:"The owner's profile Slug."`
	InventorySlug string `path:"inventorySlug" doc:"The current inventory sharing identity."`
	OnMyWishlist  bool   `query:"onMyWishlist" doc:"For authenticated non-owner viewers, only Cards with positive unmet Wishlist quantity."`
	Page          int    `query:"page" default:"1" minimum:"1" doc:"1-indexed page number."`
	Limit         int    `query:"limit" default:"24" minimum:"1" maximum:"100" doc:"Page size."`
}

func (h *SharedInventoryHandler) state(ctx context.Context, _ inventoryShareInput) (dto.InventoryShareState, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.InventoryShareState{}, err
	}
	return h.sharedSvc.State(ctx, dto.InventoryShareLookup{ProfileID: profileID})
}

func (h *SharedInventoryHandler) share(ctx context.Context, _ inventoryShareInput) (dto.InventoryShareState, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.InventoryShareState{}, err
	}
	return h.sharedSvc.Share(ctx, dto.InventoryShareLookup{ProfileID: profileID})
}

func (h *SharedInventoryHandler) unshare(ctx context.Context, _ inventoryShareInput) error {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return err
	}
	return h.sharedSvc.Unshare(ctx, dto.InventoryShareLookup{ProfileID: profileID})
}

func (h *SharedInventoryHandler) get(ctx context.Context, in sharedInventoryInput) (dto.SharedInventorySummary, error) {
	return h.sharedSvc.Get(ctx, dto.SharedInventoryLookup{ProfileSlug: in.ProfileSlug, InventorySlug: in.InventorySlug})
}

func (h *SharedInventoryHandler) listEntries(ctx context.Context, in sharedInventoryEntriesInput) ([]dto.InventoryItem, dto.PaginationMeta, error) {
	return h.sharedSvc.ListEntries(ctx, dto.SharedInventoryListRequest{
		Lookup:          dto.SharedInventoryLookup{ProfileSlug: in.ProfileSlug, InventorySlug: in.InventorySlug},
		Filter:          dto.CardFilter{Page: in.Page, Limit: in.Limit},
		ViewerProfileID: authpkg.CallerFrom(ctx).ProfileID,
		OnMyWishlist:    in.OnMyWishlist,
	})
}

func (h *SharedInventoryHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{
		endpoint.New(endpoint.Endpoint[inventoryShareInput, dto.InventoryShareState]{
			OperationID: "get-inventory-sharing",
			Method:      http.MethodGet,
			Path:        "/inventory/share",
			Summary:     "Get the current user's Master Inventory sharing state",
			Tags:        []string{"inventory"},
			SuccessCode: http.StatusOK,
			Secured:     true,
			HandlerFunc: h.state,
		}),
		endpoint.New(endpoint.Endpoint[inventoryShareInput, dto.InventoryShareState]{
			OperationID: "share-inventory",
			Method:      http.MethodPost,
			Path:        "/inventory/share",
			Summary:     "Share the current user's whole Master Inventory; keep the current link if already shared",
			Tags:        []string{"inventory"},
			SuccessCode: http.StatusOK,
			Secured:     true,
			HandlerFunc: h.share,
		}),
		endpoint.NewNoBody(endpoint.NoBodyEndpoint[inventoryShareInput]{
			OperationID: "unshare-inventory",
			Method:      http.MethodDelete,
			Path:        "/inventory/share",
			Summary:     "Stop sharing the current user's Master Inventory and revoke its link",
			Tags:        []string{"inventory"},
			Secured:     true,
			HandlerFunc: h.unshare,
		}),
	}
}

func (h *SharedInventoryHandler) ReadRoutes() []endpoint.Registrable {
	return []endpoint.Registrable{
		endpoint.New(endpoint.Endpoint[sharedInventoryInput, dto.SharedInventorySummary]{
			OperationID: "get-shared-inventory",
			Method:      http.MethodGet,
			Path:        "/shared/{profileSlug}/inventory/{inventorySlug}",
			Summary:     "Get a Shared Master Inventory's owner name; private, revoked and missing links return the same 404",
			Tags:        []string{"shared"},
			SuccessCode: http.StatusOK,
			HandlerFunc: h.get,
		}),
		endpoint.NewWithMeta(endpoint.EndpointWithMeta[sharedInventoryEntriesInput, []dto.InventoryItem, dto.PaginationMeta]{
			OperationID: "list-shared-inventory-entries",
			Method:      http.MethodGet,
			Path:        "/shared/{profileSlug}/inventory/{inventorySlug}/entries",
			Summary:     "Page live Card totals across every Collection, including private Collections and Trade Inbox, without storage details; Guests can read every page",
			Tags:        []string{"shared"},
			SuccessCode: http.StatusOK,
			HandlerFunc: h.listEntries,
		}),
	}
}
