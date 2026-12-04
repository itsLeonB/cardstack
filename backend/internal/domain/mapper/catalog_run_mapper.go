package mapper

import (
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func ToCatalogRun(run entity.CatalogRun) dto.CatalogRun {
	return dto.CatalogRun{ID: run.ID, State: run.State, Step: run.Step, Error: run.SafeError, Outcomes: run.Outcomes, CreatedAt: run.CreatedAt, UpdatedAt: run.UpdatedAt}
}
