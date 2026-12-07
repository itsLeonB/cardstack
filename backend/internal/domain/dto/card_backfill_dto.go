package dto

import "github.com/google/uuid"

// CardBackfillLink is an operator's source-identity evidence, not image validation.
type CardBackfillLink struct {
	CardID             uuid.UUID `json:"cardId"`
	Source             string    `json:"source"`
	UpstreamID         string    `json:"upstreamId"`
	Number             string    `json:"number"`
	ReferenceURL       string    `json:"referenceUrl"`
	ImageURL           string    `json:"imageUrl"`
	Evidence           string    `json:"evidence"`
	SamePrintConfirmed bool      `json:"samePrintConfirmed"`
}

type CardBackfillRequest struct {
	ExpansionSetID uuid.UUID          `json:"expansionSetId"`
	Links          []CardBackfillLink `json:"links"`
	PreviewVersion string             `json:"previewVersion,omitempty"`
}

type CardBackfillItem struct {
	Link       CardBackfillLink `json:"link"`
	State      string           `json:"state"`
	Reason     string           `json:"reason"`
	ImageState string           `json:"imageState"`
}

type CardBackfillPreview struct {
	Version string             `json:"version"`
	Items   []CardBackfillItem `json:"items"`
	Sources []CardSourceRecord `json:"sources"`
}
