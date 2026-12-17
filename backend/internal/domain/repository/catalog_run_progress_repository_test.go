package repository

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/require"
)

func TestCatalogRunRepository_HeartbeatPreservesSaveError(t *testing.T) {
	runs := NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](testDB(t)))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := runs.Heartbeat(ctx, uuid.New())
	require.ErrorIs(t, err, context.Canceled)
	require.ErrorContains(t, err, "saving catalog heartbeat")
}
