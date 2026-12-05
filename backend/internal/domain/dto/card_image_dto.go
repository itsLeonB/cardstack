package dto

import (
	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

// SourceCardImage holds validated bytes only during one external operation.
type SourceCardImage struct {
	Body        []byte
	Source      string
	ContentType string
	Version     string
	Key         string
}

// CatalogImagesRepair limits post-discovery hosting to newly created Cards; nil selects the catalog.
type CatalogImagesRepair struct {
	Cards []entity.Card
}

type CatalogImageRepairs struct {
	Repaired      int
	MissingLegacy int
}

type CardImageRefresh struct {
	CardID uuid.UUID
	Source string
}

type CardImageResult struct {
	MissingImage    bool
	State           string
	Warning         string
	UpstreamVersion string
	ImageVersion    string
}

type CardSourceImagesRefresh struct {
	Card    entity.Card
	Records []entity.CardSourceRecord
	Source  string
}

type CardSourceImageSave struct {
	Card   entity.Card
	Record entity.CardSourceRecord
	Image  SourceCardImage
	State  string
}

type CardSourceImageSaved struct {
	Card    entity.Card
	Record  entity.CardSourceRecord
	Applied bool
}
