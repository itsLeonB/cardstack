package entity

import (
	"time"

	"github.com/google/uuid"
	crud "github.com/itsLeonB/go-crud"
)

// EmbeddingBatchState is where a batch job stands in this app's bookkeeping,
// which is separate from the job's own state at Gemini.
type EmbeddingBatchState string

const (
	// EmbeddingBatchSubmitted is a job still awaiting collection. Its cards are
	// not pending for the same model and source.
	EmbeddingBatchSubmitted EmbeddingBatchState = "submitted"
	// EmbeddingBatchCollected is a job whose vectors are stored.
	EmbeddingBatchCollected EmbeddingBatchState = "collected"
	// EmbeddingBatchFailed is a job that failed or was cancelled. Its cards are
	// pending again.
	EmbeddingBatchFailed EmbeddingBatchState = "failed"
)

// EmbeddingBatch is one batch job submitted to the embedding provider. JobName
// is the provider's name for it, which collection uses to ask for the result.
type EmbeddingBatch struct {
	crud.BaseEntity
	JobName            string `gorm:"not null"`
	Correlation        string
	InputName          string
	Manifest           map[string]EmbeddingBatchImage `gorm:"serializer:json;type:jsonb;not null;default:'{}'"`
	Model              string                         `gorm:"not null"`
	Source             string                         `gorm:"not null"`
	State              EmbeddingBatchState            `gorm:"not null"`
	ImageVersions      map[string]string              `gorm:"serializer:json;type:jsonb;not null;default:'{}'"`
	CollectionAttempts int
	NextCheckAt        *time.Time
	CollectionError    string
	Outcomes           map[string]string `gorm:"serializer:json;type:jsonb;not null;default:'{}'"`
	CollectedAt        *time.Time
}

// EmbeddingBatchImage is the selection that must still own the image before a retry.
type EmbeddingBatchImage struct {
	Key          string
	Version      string
	Owner        string
	EditRevision int64
}

// EmbeddingBatchCard links a current Card to its immutable provider request key.
// RequestCardID is historical, not a Card FK: two requests can now refer to one Card.
type EmbeddingBatchCard struct {
	BatchID       uuid.UUID `gorm:"type:uuid;primaryKey"`
	CardID        uuid.UUID `gorm:"type:uuid;not null"`
	RequestCardID uuid.UUID `gorm:"type:uuid;primaryKey"`
	ImageVersion  string    `gorm:"not null;default:''"`
}

func (EmbeddingBatch) TableName() string { return "embedding_batches" }

func (EmbeddingBatchCard) TableName() string { return "embedding_batch_cards" }
