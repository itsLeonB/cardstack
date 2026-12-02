package embedding

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/ungerr"
)

type pacingKey struct{}
type pacingTransport struct{ base http.RoundTripper }

// The SDK drops response headers on BatchJob and APIError, so retain pacing per call.
func (t pacingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	response, err := t.base.RoundTrip(req)
	if err != nil {
		// net/http needs the original timeout and cancellation contracts; ungerr has no Unwrap.
		if _, ok := errors.AsType[net.Error](err); ok || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		return nil, ungerr.Wrap(err, "sending Gemini HTTP request")
	}
	if responseInfo, ok := req.Context().Value(pacingKey{}).(*collectionResponse); ok {
		responseInfo.status = response.StatusCode
		if req.URL.Query().Get("alt") == "media" {
			responseInfo.body = response.Body
		}
		wait := &responseInfo.wait
		value := response.Header.Get("Retry-After")
		if seconds, err := strconv.ParseInt(value, 10, 32); err == nil {
			*wait = max(*wait, time.Duration(seconds)*time.Second)
		} else if deadline, err := http.ParseTime(value); err == nil {
			*wait = max(*wait, time.Until(deadline))
		}
	}
	return response, nil
}

// The tagged SDK download path does not check status or close its response body.
type collectionResponse struct {
	wait   time.Duration
	status int
	body   io.ReadCloser
}

func (p collectionResponse) failure(cause error) *embedding.CollectionError {
	return &embedding.CollectionError{Cause: cause, RetryAfter: p.wait, RateLimited: p.status == http.StatusTooManyRequests, Permanent: p.status >= 400 && p.status < 500 && p.status != http.StatusRequestTimeout && p.status != http.StatusTooManyRequests}
}
