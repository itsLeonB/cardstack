package objectstore

import "time"

// ImageError classifies source-image and image-store failures for bounded retries.
// Message is safe to show; do not put addresses or response bodies in it.
type ImageError struct {
	Message    string
	State      string
	Permanent  bool
	RetryAfter time.Duration
	Cause      error
}

func (e *ImageError) Error() string { return e.Message }

func (e *ImageError) Unwrap() error { return e.Cause }
