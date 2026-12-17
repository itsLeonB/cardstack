package catalogrunner

import (
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

func mediaWarnings(evidence []entity.CatalogOperationReport) bool {
	type snapshotKey struct{ operation, name, unit string }
	type snapshot struct {
		recordedAt time.Time
		value      *int64
	}
	latest := map[snapshotKey]snapshot{}
	for _, operation := range evidence {
		for _, count := range operation.Counts {
			switch count.Name {
			case "Missing", "Missing Source images", "Invalid Source images", "Cards without a hosted image", "Source image availability unknown":
				if count.Kind == "snapshot" {
					key := snapshotKey{operation.Name, count.Name, count.Unit}
					if previous, ok := latest[key]; !ok || !operation.RecordedAt.Before(previous.recordedAt) {
						latest[key] = snapshot{operation.RecordedAt, count.Value}
					}
				} else if count.Value == nil || *count.Value > 0 {
					return true
				}
			}
		}
	}
	for _, count := range latest {
		if count.value == nil || *count.value > 0 {
			return true
		}
	}
	return false
}
