package catalogrunner

import (
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
)

func TestMediaWarningsUsesLatestMatchingSnapshot(t *testing.T) {
	older := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	report := func(origin, operation, name, unit, kind string, at time.Time, value *int64) entity.CatalogOperationReport {
		return entity.CatalogOperationReport{Name: operation, Origin: origin, RecordedAt: at, Counts: []entity.CatalogReportCount{{Name: name, Unit: unit, Kind: kind, Value: value}}}
	}
	initial := report(entity.CatalogIngest, "Card image coverage", "Cards without a hosted image", "Cards", "snapshot", older, new(int64(2)))
	final := report(entity.CatalogHostImages, "Card image coverage", "Cards without a hosted image", "Cards", "snapshot", older.Add(time.Minute), new(int64(0)))
	for _, tc := range []struct {
		name     string
		evidence []entity.CatalogOperationReport
		warning  bool
	}{
		{"repaired across origins", []entity.CatalogOperationReport{initial, final}, false},
		{"timestamp beats slice order", []entity.CatalogOperationReport{final, initial}, false},
		{"missing final snapshot", []entity.CatalogOperationReport{initial}, true},
		{"latest unknown", []entity.CatalogOperationReport{final, report(entity.CatalogHostImages, final.Name, initial.Counts[0].Name, "Cards", "snapshot", older.Add(2*time.Minute), nil)}, true},
		{"different operation", []entity.CatalogOperationReport{initial, report(entity.CatalogHostImages, "Other coverage", initial.Counts[0].Name, "Cards", "snapshot", final.RecordedAt, new(int64(0)))}, true},
		{"different count", []entity.CatalogOperationReport{initial, report(entity.CatalogHostImages, final.Name, "Missing Source images", "Cards", "snapshot", final.RecordedAt, new(int64(0)))}, true},
		{"different unit", []entity.CatalogOperationReport{initial, report(entity.CatalogHostImages, final.Name, initial.Counts[0].Name, "images", "snapshot", final.RecordedAt, new(int64(0)))}, true},
		{"attempt changes remain warnings", []entity.CatalogOperationReport{report(entity.CatalogIngest, final.Name, initial.Counts[0].Name, "Cards", "attempt-change", older, new(int64(1))), final}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.warning, mediaWarnings(tc.evidence))
		})
	}
}
