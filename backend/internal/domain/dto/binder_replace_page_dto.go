package dto

import "github.com/google/uuid"

// BinderSlotReasonUnknownCard is why a Slot asked for a Card the server does not
// know is stored Unidentified instead.
const BinderSlotReasonUnknownCard = "unknown_card"

// BinderPageReplace sets every Slot of one Page at once. Slots are in grid order
// (row by row, left to right) and must match the binder's Slot count per Page.
type BinderPageReplace struct {
	ProfileID       uuid.UUID
	CollectionID    uuid.UUID
	Page            int
	ExpectedVersion string
	OperationID     *uuid.UUID
	Slots           []BinderSlotState
}

// BinderPageConfirmationResolve fences an attempt that has no committed receipt.
type BinderPageConfirmationResolve struct {
	ProfileID    uuid.UUID
	CollectionID uuid.UUID
	Page         int
	OperationID  uuid.UUID
}

type BinderPageConfirmationResult struct {
	Outcome string                   `json:"outcome" enum:"saved,not-saved" doc:"The terminal server-recorded outcome of this Confirm attempt."`
	Result  *BinderPageReplaceResult `json:"result,omitempty" doc:"The original saved result, present only when outcome is saved."`
}

// BinderSlotState is the state one Slot is asked to hold. CardID is read only
// when State is BinderSlotCard.
type BinderSlotState struct {
	State  string
	CardID uuid.UUID
}

// BinderPageReplaceResult reports what each Slot of the Page holds now, in grid order.
type BinderPageReplaceResult struct {
	Slots []BinderSlotResult `json:"slots" doc:"What each Slot of the Page holds after the replace, in grid order."`
}

// BinderSlotResult is one Slot's stored state. Reason is set only when the Slot
// asked for a Card the server does not know and was stored Unidentified instead.
type BinderSlotResult struct {
	Row    int        `json:"row" doc:"Row of the Slot on its Page, from 1."`
	Column int        `json:"column" doc:"Column of the Slot on its Page, from 1."`
	State  string     `json:"state" enum:"empty,card,unidentified" doc:"The state the Slot was stored in."`
	CardID *uuid.UUID `json:"cardId,omitempty" doc:"The Card stored in the Slot, set only when State is card."`
	Reason string     `json:"reason,omitempty" doc:"Why the Slot was stored differently from the request: unknown_card when the Card id is not known."`
}
