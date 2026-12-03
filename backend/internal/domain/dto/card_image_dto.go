package dto

import "github.com/google/uuid"

// SourceCardImage holds validated bytes only during one external operation.
type SourceCardImage struct {
	Body        []byte
	ContentType string
	Version     string
	Key         string
}

type CardImageRefresh struct{ CardID uuid.UUID }

type CardImageResult struct {
	State           string
	Warning         string
	UpstreamVersion string
	ImageVersion    string
}
