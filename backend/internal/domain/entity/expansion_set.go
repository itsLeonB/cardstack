package entity

import (
	"time"

	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// ExpansionSet is a released batch of cards within a Game, scoped to one
// print edition/region (see GLOSSARY.md — never assumed shared across
// regions). Code is the upstream source's own set ID (e.g. TCGDex's
// "SV1V"); LocaleID is descriptive source metadata, not part of the natural
// key, which is (GameID, Code). SeriesID optionally groups this set under a
// Series (docs/adr/0008); ReleaseDate is the upstream source's own sale date
// for the set, when known.
type ExpansionSet struct {
	crud.BaseEntity
	GameID      uuid.UUID  `gorm:"type:uuid;not null;index"`
	Code        string     `gorm:"not null"`
	Name        string     `gorm:"not null"`
	LocaleID    uuid.UUID  `gorm:"type:uuid;not null;index"`
	SeriesID    *uuid.UUID `gorm:"type:uuid;index"`
	ReleaseDate *time.Time
	// SourceImageURL and ImageKey mean the same as on Card.
	SourceImageURL string `gorm:"not null;default:''"`
	ImageKey       string `gorm:"not null;default:''"`
	// CoverKey is the object-store key of the cover pre-sized to 128px from
	// the ImageKey original (docs/adr/0017); "" until manual or catalog asset
	// pre-sizing finishes. The API serves LogoKey when set, otherwise this.
	CoverKey string `gorm:"not null;default:''"`
	// CreatedBy and UpdatedBy mean the same as on Card.
	CreatedBy string `gorm:"not null"`
	UpdatedBy string `gorm:"not null"`
	// Published hides the set and its Cards from everyone but an Admin
	// (GLOSSARY.md Published). The column defaults to true, so an insert that
	// leaves Published at Go's zero value gets a published set: a writer that
	// needs an unpublished set must say so in the insert itself.
	Published bool `gorm:"not null;default:true"`
	// SourceLogoURL and LogoKey mean the same as SourceImageURL and ImageKey,
	// for the set logo that TCG Collector supplies. The logo is hosted as is.
	SourceLogoURL string `gorm:"not null;default:''"`
	LogoKey       string `gorm:"not null;default:''"`
}

func (ExpansionSet) TableName() string { return "expansion_sets" }
