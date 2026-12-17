package catalogrunner

import "github.com/itsLeonB/cardstack/backend/internal/domain/entity"

func submissionReportError(failures []entity.CatalogFailureReport) string {
	return failures[0].Reason + " " + failures[0].Action
}
