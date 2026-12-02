package catalogrunner

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/itsLeonB/ungerr"
)

func Serve(ctx context.Context, worker *Worker, address string) error {
	server := &http.Server{Addr: address, Handler: worker.Handler(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()
	var result error
	select {
	case err := <-stopped:
		if !errors.Is(err, http.ErrServerClosed) {
			result = ungerr.Wrap(err, "serving catalog worker")
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdownCtx); err != nil {
		return ungerr.Wrap(err, "stopping catalog worker HTTP")
	}
	worker.Wait()
	return result
}
