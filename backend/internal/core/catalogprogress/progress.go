// Package catalogprogress carries optional reporting, never execution decisions.
package catalogprogress

import "context"

type key struct{}

type Update struct {
	Operation string
	Processed int64
	Total     *int64
	Unit      string
}

func WithReporter(ctx context.Context, report func(Update)) context.Context {
	return context.WithValue(ctx, key{}, report)
}

// Record reports completed units. A nil total means discovery is still open.
func Record(ctx context.Context, operation string, processed int64, total *int64, unit string) {
	if report, ok := ctx.Value(key{}).(func(Update)); ok {
		report(Update{Operation: operation, Processed: processed, Total: total, Unit: unit})
	}
}
