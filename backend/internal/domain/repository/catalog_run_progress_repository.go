package repository

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ungerr"
)

// Heartbeat does not change the report's last progress timestamp.
func (r *catalogRunRepository) Heartbeat(ctx context.Context, id uuid.UUID) error {
	if id == uuid.Nil {
		return ungerr.ConflictError("Catalog attempt has no execution owner")
	}
	db, err := r.GetGormInstance(ctx)
	if err != nil {
		return fmt.Errorf("getting catalog heartbeat database: %w", err)
	}
	if err := db.Model(&entity.CatalogAttempt{}).Where("id = ? AND complete = false", id).UpdateColumn("heartbeat_at", time.Now().UTC()).Error; err != nil {
		return fmt.Errorf("saving catalog heartbeat: %w", err)
	}
	return nil
}
