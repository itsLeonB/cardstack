package catalogrunner

import "github.com/itsLeonB/cardstack/backend/internal/domain/entity"

func submissionReportError(evidence []entity.CatalogOperationReport) string {
	var rejected, unknown, unsaved int64
	for _, operation := range evidence {
		for _, count := range operation.Counts {
			if count.Value == nil {
				continue
			}
			switch count.Name {
			case "Failed provider submissions":
				rejected += *count.Value
			case "Unknown provider acceptance":
				unknown += *count.Value
			case "Accepted provider jobs not saved":
				unsaved += *count.Value
			}
		}
	}
	if unsaved > 0 {
		return "The provider accepted an embedding job, but its job ID could not be saved. Check provider jobs before manual Restart; another billable job is possible."
	}
	if rejected > 0 && unknown == 0 {
		return "Embedding submission was rejected. Fix provider access or inputs before manual Restart. Known provider jobs are reused."
	}
	return "Embedding submission failed; acceptance may be unknown. Manual Restart may create another billable job. Known jobs will be reused."
}
