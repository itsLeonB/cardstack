// Package embedding holds the production adapters behind the embedding seams in
// core/embedding: the Gemini batch embedder and the hosted-image fetcher.
package embedding

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/ungerr"
	"google.golang.org/genai"
)

// GeminiBatchEmbedder embeds images with Gemini's batch embedding jobs. A job
// reads a JSONL file uploaded with the Files API rather than inline requests,
// because inline requests are capped at 20 MB in total and a few hundred card
// images exceed that. Each line carries the image's key, which the result echoes,
// so vectors are matched by key and never by position.
type GeminiBatchEmbedder struct {
	client *genai.Client
	model  string
}

// NewGeminiBatchEmbedder returns a batch embedder that uses the Gemini Developer
// API with apiKey and embeds with model.
func NewGeminiBatchEmbedder(ctx context.Context, apiKey, model string) (*GeminiBatchEmbedder, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: apiKey, Backend: genai.BackendGeminiAPI, HTTPClient: &http.Client{Transport: pacingTransport{base: http.DefaultTransport}}})
	if err != nil {
		return nil, ungerr.Wrap(err, "creating Gemini client")
	}
	return &GeminiBatchEmbedder{client: client, model: model}, nil
}

// GeminiImageEmbedder embeds one image per call, for a scan that waits on the
// vector. It asks for the same model and dimension as GeminiBatchEmbedder, so
// its vectors are comparable with the stored ones.
type GeminiImageEmbedder struct {
	client *genai.Client
	model  string
}

// NewGeminiImageEmbedder returns an image embedder that uses the Gemini
// Developer API with apiKey and embeds with model.
func NewGeminiImageEmbedder(ctx context.Context, apiKey, model string) (*GeminiImageEmbedder, error) {
	client, err := genai.NewClient(ctx, &genai.ClientConfig{APIKey: apiKey, Backend: genai.BackendGeminiAPI, HTTPClient: &http.Client{Transport: pacingTransport{base: http.DefaultTransport}}})
	if err != nil {
		return nil, ungerr.Wrap(err, "creating Gemini client")
	}
	return &GeminiImageEmbedder{client: client, model: model}, nil
}

// imageEmbedTimeout bounds one call. It stays under the API's request timeout
// (APP_TIMEOUT, 10s by default) so a slow provider fails here, with our error,
// rather than as a cut-off request. Gemini answered in about 1.5 s at p95.
const imageEmbedTimeout = 8 * time.Second

// Embed returns the normalised vector of one image.
func (g *GeminiImageEmbedder) Embed(ctx context.Context, mimeType string, data []byte) ([]float32, error) {
	ctx, cancel := context.WithTimeout(ctx, imageEmbedTimeout)
	defer cancel()

	dimensions := int32(embedding.Dimensions)
	resp, err := g.client.Models.EmbedContent(ctx, g.model,
		[]*genai.Content{{Parts: []*genai.Part{{InlineData: &genai.Blob{MIMEType: mimeType, Data: data}}}}},
		&genai.EmbedContentConfig{OutputDimensionality: &dimensions})
	if err != nil {
		return nil, ungerr.Wrap(err, "embedding image")
	}
	if len(resp.Embeddings) != 1 || resp.Embeddings[0] == nil {
		return nil, ungerr.Unknownf("embedding image: got %d embeddings, want 1", len(resp.Embeddings))
	}
	values := resp.Embeddings[0].Values
	if len(values) != embedding.Dimensions {
		return nil, ungerr.Unknownf("embedding image: got %d values, want %d", len(values), embedding.Dimensions)
	}
	vector, err := normalise(values)
	if err != nil {
		return nil, ungerr.Wrap(err, "embedding image")
	}
	return vector, nil
}

// batchLine is one request of the input JSONL file.
type batchLine struct {
	Key     string       `json:"key"`
	Request embedRequest `json:"request"`
}

type embedRequest struct {
	Content              *genai.Content `json:"content"`
	OutputDimensionality int            `json:"output_dimensionality"`
}

// resultLine is one line of the output JSONL file: the vector or the error of
// the request with Key.
type resultLine struct {
	Key      string `json:"key"`
	Response *struct {
		Embedding *struct {
			Values []float32 `json:"values"`
		} `json:"embedding"`
	} `json:"response"`
	Error *genai.JobError `json:"error"`
}

// Prepare uploads the input without making a paid batch create request.
func (g *GeminiBatchEmbedder) Prepare(ctx context.Context, images []embedding.Image) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	// Spool JSONL to disk so raw images and a full base64 copy do not share the heap.
	input, err := os.CreateTemp("", "gemini-embedding-*.jsonl")
	if err != nil {
		return "", ungerr.Wrap(err, "creating embedding batch input")
	}
	defer func() {
		if err := input.Close(); err != nil {
			logger.Errorf("closing embedding batch input: %v", err)
		}
		if err := os.Remove(input.Name()); err != nil {
			logger.Errorf("removing embedding batch input: %v", err)
		}
	}()
	enc := json.NewEncoder(input)
	for _, img := range images {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		line := batchLine{
			Key: img.Key,
			Request: embedRequest{
				Content: &genai.Content{Parts: []*genai.Part{
					{InlineData: &genai.Blob{MIMEType: img.MIMEType, Data: img.Data}},
				}},
				OutputDimensionality: embedding.Dimensions,
			},
		}
		if err := enc.Encode(line); err != nil {
			return "", ungerr.Wrapf(err, "encoding image %s", img.Key)
		}
	}

	if err := ctx.Err(); err != nil {
		return "", err
	}
	if _, err := input.Seek(0, io.SeekStart); err != nil {
		return "", ungerr.Wrap(err, "rewinding embedding batch input")
	}
	file, err := g.client.Files.Upload(ctx, input, &genai.UploadFileConfig{MIMEType: "application/jsonl"})
	if err != nil {
		return "", ungerr.Wrap(err, "uploading embedding batch input")
	}
	return file.Name, nil
}

// Submit makes exactly one non-idempotent create request. A display name is correlation only.
func (g *GeminiBatchEmbedder) Submit(ctx context.Context, input embedding.Submission) (string, error) {
	attempts := int32(1)
	job, err := g.client.Batches.CreateEmbeddings(ctx, &g.model, &genai.EmbeddingsBatchJobSource{FileName: input.InputName}, &genai.CreateEmbeddingsBatchJobConfig{
		DisplayName: input.Correlation,
		HTTPOptions: &genai.HTTPOptions{RetryOptions: &genai.HTTPRetryOptions{Attempts: &attempts}},
	})
	if err != nil {
		failure := &embedding.SubmissionError{Cause: ungerr.Wrap(err, "creating Gemini embedding batch")}
		// Keep transport and cancellation contracts inspectable; ungerr has no Unwrap.
		if _, ok := errors.AsType[net.Error](err); ok || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			failure.Cause = err
		}
		if apiError, ok := errors.AsType[genai.APIError](err); ok && apiError.Code >= 400 && apiError.Code < 500 && apiError.Code != 408 {
			failure.Rejected = true
			g.deleteInput(ctx, input.InputName)
		}
		return "", failure
	}
	if job == nil || job.Name == "" {
		return "", &embedding.SubmissionError{Cause: ungerr.Unknownf("embedding create returned no job name")}
	}
	return job.Name, nil
}

func (g *GeminiBatchEmbedder) deleteInput(ctx context.Context, name string) {
	if _, err := g.client.Files.Delete(ctx, name, nil); err != nil {
		logger.Errorf("deleting uploaded embedding input %s: %v", name, err)
	}
}

// Collect reports the status of the job. Once it has succeeded, the result file
// is read and each vector validated and normalised.
func (g *GeminiBatchEmbedder) Collect(ctx context.Context, name string) (embedding.Outcome, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var response collectionResponse
	ctx = context.WithValue(ctx, pacingKey{}, &response)
	defer func() {
		if response.body != nil {
			if err := response.body.Close(); err != nil {
				logger.Errorf("closing embedding result download: %v", err)
			}
		}
	}()
	// Workflow owns the retry budget; each eligible check makes one SDK attempt.
	job, err := g.client.Batches.Get(ctx, name, &genai.GetBatchJobConfig{HTTPOptions: &genai.HTTPOptions{RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr(int32(1))}}})
	if err != nil {
		if apiErr, ok := errors.AsType[genai.APIError](err); ok {
			response.status = apiErr.Code
		}
		return embedding.Outcome{}, response.failure(ungerr.Wrap(err, "getting embedding batch job"))
	}
	switch job.State {
	case genai.JobStateSucceeded, genai.JobStatePartiallySucceeded:
		result, err := g.collectResults(ctx, name, job)
		if response.status >= 400 {
			return embedding.Outcome{}, response.failure(ungerr.Unknownf("embedding result download returned HTTP %d", response.status))
		}
		if err != nil {
			return result, response.failure(err)
		}
		return result, nil
	case genai.JobStateFailed, genai.JobStateCancelled, genai.JobStateExpired:
		return embedding.Outcome{Status: embedding.JobFailed, Reason: string(job.State)}, nil
	case genai.JobStateQueued, genai.JobStatePending, genai.JobStateRunning, genai.JobStateCancelling, genai.JobStateUpdating:
		if response.wait <= 0 {
			response.wait = time.Minute
		}
		return embedding.Outcome{Status: embedding.JobRunning, CheckAfter: response.wait}, nil
	default:
		return embedding.Outcome{}, &embedding.CollectionError{Cause: ungerr.Unknownf("provider job is paused or has an unreadable state"), Permanent: true}
	}
}

func (g *GeminiBatchEmbedder) collectResults(ctx context.Context, name string, job *genai.BatchJob) (embedding.Outcome, error) {
	if job.Dest == nil || job.Dest.FileName == "" {
		return embedding.Outcome{}, ungerr.Unknownf("embedding batch job %s finished without a result file", name)
	}
	data, err := g.client.Files.Download(ctx, &genai.File{DownloadURI: job.Dest.FileName}, &genai.DownloadFileConfig{HTTPOptions: &genai.HTTPOptions{RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr(int32(1))}}})
	if err != nil {
		return embedding.Outcome{}, ungerr.Wrapf(err, "downloading results of %s", name)
	}

	outcome := embedding.Outcome{
		Status:   embedding.JobSucceeded,
		Vectors:  map[string][]float32{},
		Failures: map[string]string{},
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	for dec.More() {
		var line resultLine
		if err := dec.Decode(&line); err != nil {
			return embedding.Outcome{}, ungerr.Wrapf(err, "reading results of %s", name)
		}
		vector, err := resultVector(line)
		if err != nil {
			outcome.Failures[line.Key] = err.Error()
			continue
		}
		outcome.Vectors[line.Key] = vector
	}
	return outcome, nil
}

// resultVector returns the normalised vector of one result line, or the reason
// its image did not embed.
func resultVector(line resultLine) ([]float32, error) {
	if line.Error != nil {
		return nil, errors.New(line.Error.Message)
	}
	if line.Response == nil || line.Response.Embedding == nil {
		return nil, errors.New("result has no embedding")
	}
	values := line.Response.Embedding.Values
	if len(values) != embedding.Dimensions {
		return nil, fmt.Errorf("embedding has %d values, want %d", len(values), embedding.Dimensions)
	}
	return normalise(values)
}

// normalise scales v to unit length, so cosine distance and dot product rank
// the same.
func normalise(v []float32) ([]float32, error) {
	var sum float64
	for _, x := range v {
		sum += float64(x) * float64(x)
	}
	norm := math.Sqrt(sum)
	if norm == 0 {
		return nil, errors.New("embedding is a zero vector")
	}

	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = float32(float64(x) / norm)
	}
	return out, nil
}
