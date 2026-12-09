package entity

import (
	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
	"gorm.io/datatypes"
)

// BinderPageConfirmation records a committed write or a terminal cancellation.
type BinderPageConfirmation struct {
	crud.BaseEntity
	CollectionID uuid.UUID      `gorm:"type:uuid;not null"`
	OperationID  uuid.UUID      `gorm:"type:uuid;not null"`
	Page         int            `gorm:"not null"`
	Saved        bool           `gorm:"not null"`
	RequestHash  string         `gorm:"not null"`
	Result       datatypes.JSON `gorm:"type:jsonb"`
}

func (BinderPageConfirmation) TableName() string { return "binder_page_confirmations" }
