package service

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestSharedInventoryService_StateScopesOwnerLookup(t *testing.T) {
	id := uuid.New()
	readErr := errors.New("profile read failed")
	for _, tc := range []struct {
		name      string
		profileID uuid.UUID
		profile   entity.UserProfile
		readErr   error
		status    int
	}{
		{name: "owner", profileID: id, profile: entity.UserProfile{BaseEntity: baseEntity(id), Slug: "owner"}},
		{name: "missing identity", status: http.StatusUnauthorized},
		{name: "missing owner", profileID: id, status: http.StatusNotFound},
		{name: "repository error", profileID: id, readErr: readErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			profiles := mocks.NewMockRepository[entity.UserProfile](t)
			if tc.profileID != uuid.Nil {
				profiles.EXPECT().FindFirst(ctx, crud.Specification[entity.UserProfile]{
					Model: entity.UserProfile{BaseEntity: baseEntity(tc.profileID)},
				}).Return(tc.profile, tc.readErr).Once()
			}
			svc := NewSharedInventoryService(nil, profiles, nil)

			state, err := svc.State(ctx, dto.InventoryShareLookup{ProfileID: tc.profileID})

			switch {
			case tc.readErr != nil:
				assert.ErrorIs(t, err, tc.readErr)
			case tc.status != 0:
				var appErr ungerr.AppError
				require.ErrorAs(t, err, &appErr)
				assert.Equal(t, tc.status, appErr.HttpStatus())
			default:
				require.NoError(t, err)
				assert.Equal(t, dto.InventoryShareState{ProfileSlug: "owner"}, state)
			}
		})
	}
}

func TestSharedInventoryService_GetScopesBothLinkIdentities(t *testing.T) {
	owner := entity.UserProfile{BaseEntity: baseEntity(uuid.New()), Name: "Owner Name"}
	readErr := errors.New("profile read failed")
	for _, tc := range []struct {
		name    string
		lookup  dto.SharedInventoryLookup
		profile entity.UserProfile
		readErr error
		missing bool
	}{
		{name: "shared", lookup: dto.SharedInventoryLookup{ProfileSlug: "owner", InventorySlug: "current-link"}, profile: owner},
		{name: "empty owner slug", lookup: dto.SharedInventoryLookup{InventorySlug: "current-link"}, missing: true},
		{name: "empty inventory slug", lookup: dto.SharedInventoryLookup{ProfileSlug: "owner"}, missing: true},
		{name: "unknown link", lookup: dto.SharedInventoryLookup{ProfileSlug: "owner", InventorySlug: "revoked-link"}, missing: true},
		{name: "repository error", lookup: dto.SharedInventoryLookup{ProfileSlug: "owner", InventorySlug: "current-link"}, readErr: readErr},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			profiles := mocks.NewMockRepository[entity.UserProfile](t)
			if tc.lookup.ProfileSlug != "" && tc.lookup.InventorySlug != "" {
				profiles.EXPECT().FindFirst(ctx, crud.Specification[entity.UserProfile]{
					Model: entity.UserProfile{Slug: tc.lookup.ProfileSlug, InventoryShareSlug: &tc.lookup.InventorySlug},
				}).Return(tc.profile, tc.readErr).Once()
			}
			svc := NewSharedInventoryService(nil, profiles, nil)

			summary, err := svc.Get(ctx, tc.lookup)

			switch {
			case tc.readErr != nil:
				assert.ErrorIs(t, err, tc.readErr)
			case tc.missing:
				var appErr ungerr.AppError
				require.ErrorAs(t, err, &appErr)
				assert.Equal(t, http.StatusNotFound, appErr.HttpStatus())
				assert.Equal(t, sharedInventoryNotFoundMsg, appErr.Details())
			default:
				require.NoError(t, err)
				assert.Equal(t, dto.SharedInventorySummary{OwnerName: "Owner Name"}, summary)
			}
		})
	}
}

func TestSharedInventoryService_ChangesLockOwnerInTransaction(t *testing.T) {
	link := "existing-link"
	for _, tc := range []struct {
		name    string
		share   bool
		initial *string
		update  bool
	}{
		{name: "enable", share: true, update: true},
		{name: "already shared", share: true, initial: &link},
		{name: "disable", initial: &link, update: true},
		{name: "already private"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			txCtx, cancel := context.WithCancel(ctx)
			defer cancel()
			owner := entity.UserProfile{BaseEntity: baseEntity(uuid.New()), Slug: "owner", Name: "Owner Name", InventoryShareSlug: tc.initial}
			profiles := mocks.NewMockRepository[entity.UserProfile](t)
			transactor := mocks.NewMockTransactor(t)
			transactor.EXPECT().WithinTransaction(ctx, mock.Anything).
				RunAndReturn(func(_ context.Context, fn func(context.Context) error) error { return fn(txCtx) }).Once()
			profiles.EXPECT().FindFirst(txCtx, crud.Specification[entity.UserProfile]{
				Model: entity.UserProfile{BaseEntity: baseEntity(owner.ID)}, ForUpdate: true,
			}).Return(owner, nil).Once()
			var saved entity.UserProfile
			if tc.update {
				profiles.EXPECT().Update(txCtx, mock.Anything).
					RunAndReturn(func(_ context.Context, profile entity.UserProfile) (entity.UserProfile, error) {
						saved = profile
						return profile, nil
					}).Once()
			}
			svc := NewSharedInventoryService(transactor, profiles, nil)
			lookup := dto.InventoryShareLookup{ProfileID: owner.ID}
			if tc.share {
				state, err := svc.Share(ctx, lookup)
				require.NoError(t, err)
				assert.Equal(t, owner.Slug, state.ProfileSlug)
				if tc.initial != nil {
					assert.Equal(t, *tc.initial, state.Slug)
				} else {
					_, err := uuid.Parse(state.Slug)
					require.NoError(t, err)
					require.NotNil(t, saved.InventoryShareSlug)
					assert.Equal(t, state.Slug, *saved.InventoryShareSlug)
				}
			} else {
				require.NoError(t, svc.Unshare(ctx, lookup))
				assert.Nil(t, saved.InventoryShareSlug)
			}
			if tc.update {
				expected := owner
				expected.InventoryShareSlug = saved.InventoryShareSlug
				assert.Equal(t, expected, saved, "sharing must not change other profile fields")
			}
		})
	}
}

func TestSharedInventoryService_ChangesRejectMissingOwner(t *testing.T) {
	for _, share := range []bool{true, false} {
		name := "unshare"
		if share {
			name = "share"
		}
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			id := uuid.New()
			profiles := mocks.NewMockRepository[entity.UserProfile](t)
			transactor := mocks.NewMockTransactor(t)
			transactor.EXPECT().WithinTransaction(ctx, mock.Anything).
				RunAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Once()
			profiles.EXPECT().FindFirst(ctx, crud.Specification[entity.UserProfile]{
				Model: entity.UserProfile{BaseEntity: baseEntity(id)}, ForUpdate: true,
			}).Return(entity.UserProfile{}, nil).Once()
			svc := NewSharedInventoryService(transactor, profiles, nil)
			lookup := dto.InventoryShareLookup{ProfileID: id}
			var err error
			if share {
				_, err = svc.Share(ctx, lookup)
			} else {
				err = svc.Unshare(ctx, lookup)
			}
			var appErr ungerr.AppError
			require.ErrorAs(t, err, &appErr)
			assert.Equal(t, http.StatusNotFound, appErr.HttpStatus())
		})
	}
}
