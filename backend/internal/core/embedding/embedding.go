// Package embedding defines the seams between the card embedding batch job and
// the outside world: the embedding provider and the image host. The production
// adapters live in adapters/embedding; tests use the generated mocks.
package embedding

import (
	"context"
	"time"
)

// Dimensions is the vector length asked of the provider. 1536 is the largest
// size Gemini recommends that stays under pgvector's 2000-dimension index limit
// (ADR-0018).
const Dimensions = 1536

// Image is one card image ready to embed. Key is the caller's identity for the
// image (the card's ID), echoed back with its vector or failure.
type Image struct {
	Key      string
	MIMEType string
	Data     []byte
}

// JobStatus is where a batch job stands at the provider, reduced to what the
// caller acts on.
type JobStatus string

const (
	// JobRunning is a job not yet finished (pending, queued, running or paused).
	JobRunning JobStatus = "running"
	// JobSucceeded is a finished job whose results are in Outcome.
	JobSucceeded JobStatus = "succeeded"
	// JobFailed is a job that failed, was cancelled or expired, and so has no
	// results.
	JobFailed JobStatus = "failed"
)

// CollectionError keeps provider pacing and read classification outside ungerr.
type CollectionError struct {
	Cause       error
	RetryAfter  time.Duration
	Permanent   bool
	RateLimited bool
}

func (e *CollectionError) Error() string { return e.Cause.Error() }
func (e *CollectionError) Unwrap() error { return e.Cause }

// Outcome is what Collect reports for a job. Vectors and Failures are set only
// once the job has succeeded.
type Outcome struct {
	CheckAfter time.Duration
	Status     JobStatus
	// Reason says why a failed job failed.
	Reason string
	// Vectors holds the unit-length vectors of the images that embedded, keyed by
	// Image.Key.
	Vectors map[string][]float32
	// Failures holds the error of each image that did not embed, keyed by
	// Image.Key.
	Failures map[string]string
}

// Submission names retained provider input and a durable local correlation, not an idempotency key.
type Submission struct {
	Correlation string
	InputName   string
}

// SubmissionError preserves its cause without exposing it in public error text.
type SubmissionError struct {
	Rejected bool // The provider explicitly refused the create; false means acceptance is unknown.
	Cause    error
}

func (e *SubmissionError) Error() string { return "Embedding submission failed" }
func (e *SubmissionError) Unwrap() error { return e.Cause }

// BatchEmbedder separates input upload from paid create so callers can save both boundaries.
type BatchEmbedder interface {
	Prepare(ctx context.Context, images []Image) (string, error)
	Submit(ctx context.Context, input Submission) (string, error)
	Collect(ctx context.Context, job string) (Outcome, error)
}

// ImageEmbedder embeds one image and returns its unit-length vector of
// Dimensions values, for a request that waits on the result. It must embed the
// way BatchEmbedder does, because a query only compares with vectors made by
// the same model and settings.
type ImageEmbedder interface {
	Embed(ctx context.Context, mimeType string, data []byte) ([]float32, error)
}

// ImageFetcher downloads one hosted image by its full address and returns it as
// a PNG or JPEG, the types the provider accepts.
type ImageFetcher interface {
	Fetch(ctx context.Context, url string) (mimeType string, data []byte, err error)
}
