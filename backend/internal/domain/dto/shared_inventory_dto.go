package dto

import "github.com/google/uuid"

type InventoryShareLookup struct {
	ProfileID uuid.UUID
}

type InventoryShareState struct {
	ProfileSlug string `json:"profileSlug" doc:"The owner's profile Slug."`
	Slug        string `json:"slug" doc:"The current sharing identity; empty while private."`
}

type SharedInventoryLookup struct {
	ProfileSlug   string
	InventorySlug string
}

type SharedInventoryListRequest struct {
	Lookup SharedInventoryLookup
	Page   int
	Limit  int
}

type SharedInventorySummary struct {
	OwnerName string `json:"ownerName" doc:"The owner's full name, never their email."`
}
