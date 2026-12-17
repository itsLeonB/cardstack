package service

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

type catalogMediaReportKey struct{}

// CatalogMediaReport records evidence only; it never decides whether work can run.
type CatalogMediaReport struct {
	mu      sync.Mutex
	origin  string
	reports map[string][]entity.CatalogOperationReport
}

func WithCatalogMediaReport(ctx context.Context, origin string) (context.Context, *CatalogMediaReport) {
	report := &CatalogMediaReport{origin: origin, reports: map[string][]entity.CatalogOperationReport{}}
	return context.WithValue(ctx, catalogMediaReportKey{}, report), report
}

func RecordCatalogMediaCount(ctx context.Context, step, operation string, count entity.CatalogReportCount) {
	report, ok := ctx.Value(catalogMediaReportKey{}).(*CatalogMediaReport)
	if !ok {
		return
	}
	report.mu.Lock()
	defer report.mu.Unlock()
	operationReport := report.operation(step, operation)
	j := slices.IndexFunc(operationReport.Counts, func(item entity.CatalogReportCount) bool { return item.Name == count.Name })
	if j < 0 {
		operationReport.Counts = append(operationReport.Counts, count)
	} else if count.Kind == "snapshot" {
		operationReport.Counts[j] = count
	} else if count.Value != nil && operationReport.Counts[j].Value != nil {
		operationReport.Counts[j].Value = new(*operationReport.Counts[j].Value + *count.Value)
	}
}

// operation requires the caller to hold mu while updating the returned counts.
func (r *CatalogMediaReport) operation(step, name string) *entity.CatalogOperationReport {
	operations := r.reports[step]
	i := slices.IndexFunc(operations, func(item entity.CatalogOperationReport) bool { return item.Name == name })
	if i < 0 {
		operations = append(operations, entity.CatalogOperationReport{Name: name, Origin: r.origin})
		i = len(operations) - 1
		r.reports[step] = operations
	}
	operations[i].RecordedAt = time.Now().UTC()
	return &operations[i]
}

func (r *CatalogMediaReport) Reports() map[string][]entity.CatalogOperationReport {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.reports
}
