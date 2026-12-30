package service

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/itsLeonB/ungerr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestEventService_UpdateValidationAndRetries(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*dto.EventUpdateRequest)
		status int
	}{
		{"retry keeps recorded Deck", func(*dto.EventUpdateRequest) {}, http.StatusOK},
		{"retry with same Deck", func(r *dto.EventUpdateRequest) { r.DeckID = uuid.MustParse("0190a000-0000-7000-8000-000000000001") }, http.StatusOK},
		{"independent save", func(r *dto.EventUpdateRequest) { r.SaveKey = uuid.New() }, http.StatusConflict},
		{"missing save key", func(r *dto.EventUpdateRequest) { r.SaveKey = uuid.Nil }, http.StatusBadRequest},
		{"blank name", func(r *dto.EventUpdateRequest) { r.Name = "  " }, http.StatusBadRequest},
		{"invalid date", func(r *dto.EventUpdateRequest) { r.Date = "2026-02-30" }, http.StatusBadRequest},
		{"zero year", func(r *dto.EventUpdateRequest) { r.Date = "0000-01-01" }, http.StatusBadRequest},
		{"stale name", func(r *dto.EventUpdateRequest) { r.Name = "Other" }, http.StatusConflict},
		{"stale date", func(r *dto.EventUpdateRequest) { r.Date = "2026-10-11" }, http.StatusConflict},
		{"stale Deck", func(r *dto.EventUpdateRequest) { r.DeckID = uuid.New() }, http.StatusConflict},
		{"older version", func(r *dto.EventUpdateRequest) { r.Version = 0 }, http.StatusConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			profileID, eventID, saveKey := uuid.New(), uuid.New(), uuid.New()
			saved := entity.Event{
				BaseEntity: baseEntity(eventID), ProfileID: profileID, Version: 2, SaveKey: saveKey,
				Name: "Renamed", Date: time.Date(2026, 10, 10, 0, 0, 0, 0, time.UTC),
				DeckID:          uuid.MustParse("0190a000-0000-7000-8000-000000000001"),
				DeckDisplayName: "Recorded build", DeckKeyPokemon: []string{"Budew"},
			}
			req := dto.EventUpdateRequest{
				EventLookup: dto.EventLookup{ProfileID: profileID, EventID: eventID},
				Name:        " Renamed ", Date: "2026-10-10", Version: 1, SaveKey: saveKey,
			}
			tc.change(&req)
			repo := mocks.NewMockEventRepository(t)
			tx := mocks.NewMockTransactor(t)
			tx.EXPECT().WithinTransaction(ctx, mock.Anything).
				RunAndReturn(func(ctx context.Context, fn func(context.Context) error) error { return fn(ctx) }).Once()
			repo.EXPECT().GetOwnedEvent(ctx, profileID, eventID, true).Return(saved, nil).Once()
			if tc.status == http.StatusOK {
				repo.EXPECT().GetOwnedEvent(ctx, profileID, eventID, false).Return(saved, nil).Once()
			}
			svc := NewEventService(tx, repo, nil, nil, nil, nil)
			got, err := svc.Update(ctx, req)
			if tc.status == http.StatusOK {
				require.NoError(t, err)
				assert.Equal(t, 2, got.Version)
				assert.Equal(t, "Renamed", got.Name)
				assert.Equal(t, "Recorded build", got.Deck.DisplayName)
			} else {
				var appErr ungerr.AppError
				require.ErrorAs(t, err, &appErr)
				assert.Equal(t, tc.status, appErr.HttpStatus())
			}
		})
	}
}
