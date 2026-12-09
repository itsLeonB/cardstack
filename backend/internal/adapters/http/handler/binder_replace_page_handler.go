package handler

import (
	"context"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
)

type binderPageReplaceInput struct {
	ID   uuid.UUID `path:"id" doc:"Collection ID"`
	Page int       `path:"page" minimum:"1" doc:"Page number in turning order, counted from 1."`
	Body binderPageReplaceBody
}

// The maxItems cap is the largest Layout, 6 × 6 Slots (entity.MaxBinderSlotsPerPage).
// A struct tag cannot read a constant, so binder_replace_page_handler_test.go
// fails if the two drift apart.
type binderPageReplaceBody struct {
	ExpectedVersion string               `json:"expectedVersion,omitempty" doc:"Page version read before review. Required with operationId; a changed Page or grid returns 409 binder_page_changed without writing Slots."`
	OperationID     *uuid.UUID           `json:"operationId,omitempty" doc:"Fresh UUID for this Confirm attempt. Reuse returns its original result without rewriting Slots; recovery can cancel an attempt that has not committed."`
	Slots           []binderPageSlotBody `json:"slots" required:"true" maxItems:"36" doc:"One state per Slot in grid order: row by row, left to right. The count must match the binder's Layout."`
}

type binderPageSlotBody struct {
	State  string    `json:"state" required:"true" enum:"empty,card,unidentified" doc:"empty: no card; card: holds the Card in cardId; unidentified: holds a card not yet identified."`
	CardID uuid.UUID `json:"cardId,omitempty" doc:"The Card, read only when state is card. An id the server does not know is stored as unidentified and reported for that Slot."`
}

// replacePage returns what each Slot holds after the replace, so the client can
// show the result without a second read.
func (h *BinderHandler) replacePage(ctx context.Context, in binderPageReplaceInput) (dto.BinderPageReplaceResult, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.BinderPageReplaceResult{}, err
	}

	slots := make([]dto.BinderSlotState, len(in.Body.Slots))
	for i, slot := range in.Body.Slots {
		slots[i] = dto.BinderSlotState{State: slot.State, CardID: slot.CardID}
	}

	return h.slotSvc.ReplacePage(ctx, dto.BinderPageReplace{
		ProfileID:       profileID,
		CollectionID:    in.ID,
		Page:            in.Page,
		OperationID:     in.Body.OperationID,
		ExpectedVersion: in.Body.ExpectedVersion,
		Slots:           slots,
	})
}

type binderPageConfirmationResolveInput struct {
	ID          uuid.UUID `path:"id" doc:"Collection ID"`
	Page        int       `path:"page" minimum:"1" doc:"Page number of the Confirm attempt."`
	OperationID uuid.UUID `path:"operationId" doc:"UUID of the Confirm attempt to resolve."`
}

func (h *BinderHandler) resolvePageConfirmation(ctx context.Context, in binderPageConfirmationResolveInput) (dto.BinderPageConfirmationResult, error) {
	profileID, err := requireProfileID(ctx)
	if err != nil {
		return dto.BinderPageConfirmationResult{}, err
	}
	return h.slotSvc.ResolvePageConfirmation(ctx, dto.BinderPageConfirmationResolve{ProfileID: profileID, CollectionID: in.ID, Page: in.Page, OperationID: in.OperationID})
}
