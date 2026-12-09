package service

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

const sharedInventoryNotFoundMsg = "shared inventory not found"

type SharedInventoryService interface {
	State(context.Context, dto.InventoryShareLookup) (dto.InventoryShareState, error)
	Share(context.Context, dto.InventoryShareLookup) (dto.InventoryShareState, error)
	Unshare(context.Context, dto.InventoryShareLookup) error
	Get(context.Context, dto.SharedInventoryLookup) (dto.SharedInventorySummary, error)
	ListEntries(context.Context, dto.SharedInventoryListRequest) ([]dto.InventoryItem, dto.PaginationMeta, error)
	ListFacets(context.Context, dto.SharedInventoryListRequest) (dto.CatalogFacets, error)
}

type sharedInventoryService struct {
	transactor crud.Transactor
	profiles   crud.Repository[entity.UserProfile]
	inventory  InventoryService
}

func NewSharedInventoryService(transactor crud.Transactor, profiles crud.Repository[entity.UserProfile], inventory InventoryService) SharedInventoryService {
	return &sharedInventoryService{transactor: transactor, profiles: profiles, inventory: inventory}
}

func (s *sharedInventoryService) getOwner(ctx context.Context, req dto.InventoryShareLookup, lock bool) (entity.UserProfile, error) {
	if req.ProfileID == uuid.Nil {
		return entity.UserProfile{}, ungerr.UnauthorizedError("missing profile")
	}
	profile, err := s.profiles.FindFirst(ctx, crud.Specification[entity.UserProfile]{
		Model:     entity.UserProfile{BaseEntity: crud.BaseEntity{ID: req.ProfileID}},
		ForUpdate: lock,
	})
	if err != nil {
		return entity.UserProfile{}, err
	}
	if profile.IsZero() {
		return entity.UserProfile{}, ungerr.NotFoundError(sharedInventoryNotFoundMsg)
	}
	return profile, nil
}

func (s *sharedInventoryService) State(ctx context.Context, req dto.InventoryShareLookup) (dto.InventoryShareState, error) {
	profile, err := s.getOwner(ctx, req, false)
	if err != nil {
		return dto.InventoryShareState{}, err
	}
	state := dto.InventoryShareState{ProfileSlug: profile.Slug}
	if profile.InventoryShareSlug != nil {
		state.Slug = *profile.InventoryShareSlug
	}
	return state, nil
}

func (s *sharedInventoryService) Share(ctx context.Context, req dto.InventoryShareLookup) (dto.InventoryShareState, error) {
	var state dto.InventoryShareState
	err := s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		profile, err := s.getOwner(ctx, req, true)
		if err != nil {
			return err
		}
		if profile.InventoryShareSlug == nil {
			id, err := uuid.NewRandom()
			if err != nil {
				return ungerr.Wrap(err, "making inventory sharing identity")
			}
			slug := id.String()
			profile.InventoryShareSlug = &slug
			if _, err := s.profiles.Update(ctx, profile); err != nil {
				return err
			}
		}
		state = dto.InventoryShareState{ProfileSlug: profile.Slug, Slug: *profile.InventoryShareSlug}
		return nil
	})
	return state, err
}

func (s *sharedInventoryService) Unshare(ctx context.Context, req dto.InventoryShareLookup) error {
	return s.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		profile, err := s.getOwner(ctx, req, true)
		if err != nil {
			return err
		}
		if profile.InventoryShareSlug == nil {
			return nil
		}
		profile.InventoryShareSlug = nil
		_, err = s.profiles.Update(ctx, profile)
		return err
	})
}

func (s *sharedInventoryService) resolve(ctx context.Context, req dto.SharedInventoryLookup) (entity.UserProfile, error) {
	if req.ProfileSlug == "" || req.InventorySlug == "" {
		return entity.UserProfile{}, ungerr.NotFoundError(sharedInventoryNotFoundMsg)
	}
	profile, err := s.profiles.FindFirst(ctx, crud.Specification[entity.UserProfile]{
		Model: entity.UserProfile{Slug: req.ProfileSlug, InventoryShareSlug: &req.InventorySlug},
	})
	if err != nil {
		return entity.UserProfile{}, err
	}
	if profile.IsZero() {
		return entity.UserProfile{}, ungerr.NotFoundError(sharedInventoryNotFoundMsg)
	}
	return profile, nil
}

func (s *sharedInventoryService) Get(ctx context.Context, req dto.SharedInventoryLookup) (dto.SharedInventorySummary, error) {
	profile, err := s.resolve(ctx, req)
	if err != nil {
		return dto.SharedInventorySummary{}, err
	}
	return dto.SharedInventorySummary{OwnerName: profile.Name}, nil
}

func (s *sharedInventoryService) ListEntries(ctx context.Context, req dto.SharedInventoryListRequest) ([]dto.InventoryItem, dto.PaginationMeta, error) {
	profile, err := s.resolve(ctx, req.Lookup)
	if err != nil {
		return nil, dto.PaginationMeta{}, err
	}
	if req.ViewerProfileID == profile.ID {
		req.ViewerProfileID = uuid.Nil
	}
	// The owner read already aggregates every source and excludes unpublished catalog content.
	return s.inventory.ListMasterInventory(ctx, dto.MasterInventoryRequest{
		ProfileID:       profile.ID,
		Filter:          req.Filter,
		ViewerProfileID: req.ViewerProfileID,
		OnMyWishlist:    req.OnMyWishlist,
	})
}

func (s *sharedInventoryService) ListFacets(ctx context.Context, req dto.SharedInventoryListRequest) (dto.CatalogFacets, error) {
	profile, err := s.resolve(ctx, req.Lookup)
	if err != nil {
		return dto.CatalogFacets{}, err
	}
	return s.inventory.ListMasterFacets(ctx, dto.MasterInventoryRequest{
		ProfileID: profile.ID,
		Filter:    req.Filter,
	})
}
