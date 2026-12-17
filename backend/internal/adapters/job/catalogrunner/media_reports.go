package catalogrunner

import "github.com/itsLeonB/cardstack/backend/internal/domain/entity"

func mediaWarnings(evidence []entity.CatalogOperationReport) bool {
	for _, operation := range evidence {
		for _, count := range operation.Counts {
			switch count.Name {
			case "Missing", "Missing Source images", "Invalid Source images", "Cards without a hosted image", "Source image availability unknown":
				if count.Value == nil || *count.Value > 0 {
					return true
				}
			}
		}
	}
	return false
}
