package catalogrunner

import (
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func mediaWarnings(evidence []entity.CatalogOperationReport) bool {
	return mapper.CatalogMediaWarningGroups(evidence) > 0
}
