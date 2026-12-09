package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// BinderPageInsertion keeps the request and original result of one committed insertion.
type BinderPageInsertion struct {
	crud.BaseEntity
	CollectionID      uuid.UUID `gorm:"type:uuid;not null"`
	OperationID       uuid.UUID `gorm:"type:uuid;not null"`
	Page              int       `gorm:"not null"`
	Placement         string    `gorm:"not null"`
	ReserveLastPage   bool      `gorm:"not null"`
	ExpectedLeafCount int       `gorm:"not null"`
	ResultRows        int       `gorm:"not null"`
	ResultColumns     int       `gorm:"not null"`
	ResultLeafCount   int       `gorm:"not null"`
}

func (BinderPageInsertion) TableName() string { return "binder_page_insertions" }
