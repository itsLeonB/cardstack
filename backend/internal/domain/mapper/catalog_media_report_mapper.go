package mapper

import (
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

// CatalogMediaWarningGroups counts categories once, using only the latest matching snapshot.
func CatalogMediaWarningGroups(evidence []entity.CatalogOperationReport) int {
	type key struct{ operation, name, unit string }
	type snapshot struct {
		recordedAt time.Time
		value      *int64
	}
	latest := map[key]snapshot{}
	warnings := map[key]bool{}
	for _, operation := range evidence {
		for _, count := range operation.Counts {
			switch count.Name {
			case "Missing", "Missing Source images", "Invalid Source images", "Cards without a hosted image", "Source image availability unknown":
				category := key{operation.Name, count.Name, count.Unit}
				if count.Kind == "snapshot" {
					if previous, ok := latest[category]; !ok || !operation.RecordedAt.Before(previous.recordedAt) {
						latest[category] = snapshot{operation.RecordedAt, count.Value}
					}
				} else if count.Value == nil || *count.Value > 0 {
					warnings[category] = true
				}
			}
		}
	}
	for category, count := range latest {
		if count.value == nil || *count.value > 0 {
			warnings[category] = true
		}
	}
	return len(warnings)
}
