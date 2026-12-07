package dto

import (
	"github.com/google/uuid"
)

// CardMergeRequest names the ordered pair reviewed by the Admin.
type CardMergeRequest struct {
	CardAID    uuid.UUID  `json:"card_a_id" required:"true"`
	CardBID    uuid.UUID  `json:"card_b_id" required:"true"`
	SurvivorID *uuid.UUID `json:"survivor_id,omitempty"`
}

type CardMergeConfirmation struct {
	CardAID            uuid.UUID  `json:"card_a_id" required:"true"`
	CardBID            uuid.UUID  `json:"card_b_id" required:"true"`
	SurvivorID         *uuid.UUID `json:"survivor_id,omitempty"`
	PreviewToken       uuid.UUID  `json:"preview_token" required:"true"`
	SamePrintConfirmed bool       `json:"same_print_confirmed" required:"true" doc:"Explicit confirmation that these are the same printed design, not merely similar Cards."`
}

type CardMergeCard struct {
	ID             uuid.UUID      `json:"id"`
	ExpansionSetID uuid.UUID      `json:"expansion_set_id"`
	GameID         uuid.UUID      `json:"game_id"`
	LocaleID       uuid.UUID      `json:"locale_id"`
	LocalID        string         `json:"local_id"`
	Name           string         `json:"name"`
	Category       string         `json:"category"`
	Illustrator    string         `json:"illustrator"`
	Tags           []string       `json:"tags"`
	RarityID       uuid.UUID      `json:"rarity_id"`
	Attributes     map[string]any `json:"attributes"`
	CreatedBy      string         `json:"created_by"`
	UpdatedBy      string         `json:"updated_by"`
	ImageURL       string         `json:"image_url"`
	ImageVersion   string         `json:"image_version"`
}

type CardMergePreview struct {
	PreviewToken    uuid.UUID          `json:"preview_token"`
	SurvivorID      *uuid.UUID         `json:"survivor_id,omitempty"`
	BlockedReasons  []string           `json:"blocked_reasons"`
	ReferenceCounts map[string]int64   `json:"reference_counts" doc:"Aggregate counts for both Cards; never owner identities or holding details."`
	Cards           []CardMergeCard    `json:"cards"`
	Sources         []CardSourceRecord `json:"sources"`
	ProposedOutcome *CardMergeCard     `json:"proposed_outcome,omitempty"`
}

type CardMergeResult struct {
	SurvivorID uuid.UUID `json:"survivor_id"`
	RetiredID  uuid.UUID `json:"retired_id"`
	RepairID   uuid.UUID `json:"repair_id"`
}
