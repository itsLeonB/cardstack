package catalogrunner

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
)

func (w *Worker) heartbeat(ctx context.Context, id uuid.UUID) func() {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				saveCtx, stop := context.WithTimeout(ctx, 5*time.Second)
				if err := w.runs.Heartbeat(saveCtx, id); err != nil {
					logger.Errorf("catalog attempt %s: heartbeat write failed: %v", id, err)
				}
				stop()
			}
		}
	}()
	return func() { cancel(); <-done }
}
