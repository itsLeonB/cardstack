package embedding

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/embedding"
	"github.com/itsLeonB/ungerr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/genai"
)

// fakeGemini answers the Gemini Developer API calls the batch embedder makes:
// the resumable file upload, batch create and get, and the result download.
type fakeGemini struct {
	srv           *httptest.Server
	discardUpload bool
	uploadStatus  int
	onUploadStart func()
	uploaded      []byte
	createdAt     string
	jobState      string
	// noOutput makes a finished job report no result file.
	noOutput bool
	results  string
	// createStatus, when set, makes the batch create call fail with that status.
	createStatus int
	creates      int
	// deleteStatus, when set, makes the file delete call fail with that status.
	deleteStatus int
	// deleted records that the uploaded input file was deleted.
	deleted bool
}

func newFakeGemini(t testing.TB) *fakeGemini {
	t.Helper()
	f := &fakeGemini{}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeGemini) serve(w http.ResponseWriter, r *http.Request) {
	if f.discardUpload && r.URL.Path == "/upload-target" {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	switch {
	case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/files/input-1"):
		f.deleted = true
		if f.deleteStatus != 0 {
			http.Error(w, "delete refused", f.deleteStatus)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	case r.Header.Get("X-Goog-Upload-Command") == "start":
		if f.onUploadStart != nil {
			f.onUploadStart()
		}
		w.Header().Set("X-Goog-Upload-URL", f.srv.URL+"/upload-target")
	case r.URL.Path == "/upload-target":
		if f.uploadStatus != 0 {
			http.Error(w, "upload refused", f.uploadStatus)
			return
		}
		f.uploaded = append(f.uploaded, body...)
		if !strings.Contains(r.Header.Get("X-Goog-Upload-Command"), "finalize") {
			w.Header().Set("X-Goog-Upload-Status", "active")
			_, _ = w.Write([]byte("{}"))
			return
		}
		w.Header().Set("X-Goog-Upload-Status", "final")
		_, _ = w.Write([]byte(`{"file":{"name":"files/input-1","uri":"` + f.srv.URL + `/files/input-1"}}`))
	case strings.HasSuffix(r.URL.Path, ":asyncBatchEmbedContent"):
		f.creates++
		if f.createStatus != 0 {
			http.Error(w, "create refused", f.createStatus)
			return
		}
		f.createdAt = string(body)
		_, _ = w.Write([]byte(`{"name":"batches/job-1","metadata":{"state":"JOB_STATE_PENDING"}}`))
	case strings.HasSuffix(r.URL.Path, "/batches/job-1"):
		output := `,"output":{"responsesFile":"files/output-1"}`
		if f.noOutput {
			output = ""
		}
		_, _ = w.Write([]byte(`{"name":"batches/job-1","metadata":{"state":"` + f.jobState + `"` + output + `}}`))
	case strings.HasSuffix(r.URL.Path, "/files/output-1:download"):
		_, _ = w.Write([]byte(f.results))
	default:
		http.NotFound(w, r)
	}
}

func newTestEmbedder(t testing.TB, f *fakeGemini) *GeminiBatchEmbedder {
	t.Helper()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:      "test-key",
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: f.srv.URL, RetryOptions: &genai.HTTPRetryOptions{Attempts: genai.Ptr(int32(5))}},
	})
	require.NoError(t, err)
	return &GeminiBatchEmbedder{client: client, model: "gemini-embedding-2"}
}

// BenchmarkGeminiBatchEmbedder_Prepare measures allocations, not peak RSS; the fake discards upload chunks.
func BenchmarkGeminiBatchEmbedder_Prepare(b *testing.B) {
	f := newFakeGemini(b)
	f.discardUpload = true
	e := newTestEmbedder(b, f)
	images := make([]embedding.Image, 16)
	for i := range images {
		images[i] = embedding.Image{Key: "card", MIMEType: "image/png", Data: make([]byte, 1<<20)}
	}
	b.ReportAllocs()
	b.SetBytes(16 << 20)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, err := e.Prepare(b.Context(), images)
		require.NoError(b, err)
	}
}

func TestGeminiBatchEmbedder_PrepareCleansUpAfterFailure(t *testing.T) {
	for _, scenario := range []string{"upload refused", "canceled before preparation", "canceled during upload", "temp directory missing"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("TMPDIR", dir)
			f := newFakeGemini(t)
			e := newTestEmbedder(t, f)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			switch scenario {
			case "upload refused":
				f.uploadStatus = http.StatusBadRequest
			case "canceled before preparation":
				cancel()
			case "canceled during upload":
				f.onUploadStart = cancel
			case "temp directory missing":
				t.Setenv("TMPDIR", filepath.Join(dir, "missing"))
			}
			input, err := e.Prepare(ctx, []embedding.Image{{Key: "card", MIMEType: "image/png", Data: []byte("png")}})
			require.Error(t, err)
			assert.Empty(t, input)
			assert.Zero(t, f.creates)
			if strings.HasPrefix(scenario, "canceled") {
				assert.ErrorContains(t, err, context.Canceled.Error())
				assert.ErrorIs(t, ctx.Err(), context.Canceled)
			}
			entries, err := os.ReadDir(dir)
			require.NoError(t, err)
			assert.Empty(t, entries)
		})
	}
}

func TestGeminiBatchEmbedder_PrepareCleansUpAfterWriteFailure(t *testing.T) {
	if os.Getenv("GEMINI_TEST_WRITE_LIMIT") == "" {
		// A child process keeps the real file-size limit out of other tests.
		cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestGeminiBatchEmbedder_PrepareCleansUpAfterWriteFailure$")
		cmd.Env = append(os.Environ(), "GEMINI_TEST_WRITE_LIMIT=1")
		output, err := cmd.CombinedOutput()
		require.NoError(t, err, "%s", output)
		return
	}
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	f := newFakeGemini(t)
	e := newTestEmbedder(t, f)
	signal.Ignore(syscall.SIGXFSZ)
	require.NoError(t, syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: 1024, Max: 1024}))
	input, err := e.Prepare(t.Context(), []embedding.Image{{Key: "card", MIMEType: "image/png", Data: make([]byte, 4096)}})
	require.ErrorContains(t, err, "encoding image card")
	assert.Empty(t, input)
	assert.Empty(t, f.uploaded)
	assert.Zero(t, f.creates)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

// cancelAfterWriteContext cancels once preparation writes its first image to disk.
type cancelAfterWriteContext struct {
	context.Context
	cancel  context.CancelFunc
	dir     string
	written string
}

func (c *cancelAfterWriteContext) Err() error {
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		data, err := os.ReadFile(filepath.Join(c.dir, entry.Name()))
		if err != nil {
			return err
		}
		if len(data) > 0 {
			c.written = string(data)
			c.cancel()
			break
		}
	}
	return c.Context.Err()
}

func TestGeminiBatchEmbedder_PrepareStopsBetweenImages(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	f := newFakeGemini(t)
	e := newTestEmbedder(t, f)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	preparing := &cancelAfterWriteContext{Context: ctx, cancel: cancel, dir: dir}
	input, err := e.Prepare(preparing, []embedding.Image{
		{Key: "first", MIMEType: "image/png", Data: []byte("png-a")},
		{Key: "second", MIMEType: "image/png", Data: []byte("png-b")},
	})
	require.ErrorIs(t, err, context.Canceled)
	assert.Contains(t, preparing.written, `"key":"first"`)
	assert.NotContains(t, preparing.written, `"key":"second"`)
	assert.Empty(t, input)
	assert.Empty(t, f.uploaded)
	assert.Zero(t, f.creates)
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)
}

// axisVector is a vector of the configured dimension with value on one axis.
func submitTestBatch(e *GeminiBatchEmbedder, ctx context.Context, images []embedding.Image) (string, error) {
	input, err := e.Prepare(ctx, images)
	if err != nil {
		return "", err
	}
	return e.Submit(ctx, embedding.Submission{Correlation: "catalog-wire-test", InputName: input})
}

func axisVector(axis int, value float32) []float32 {
	v := make([]float32, embedding.Dimensions)
	v[axis] = value
	return v
}

// vectorResult is one output line whose embedding is values.
func vectorResult(t *testing.T, key string, values []float32) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{
		"key":      key,
		"response": map[string]any{"embedding": map[string]any{"values": values}},
	})
	require.NoError(t, err)
	return string(line)
}

// errorResult is one output line whose request failed with message.
func errorResult(t *testing.T, key, message string) string {
	t.Helper()
	line, err := json.Marshal(map[string]any{"key": key, "error": map[string]any{"message": message}})
	require.NoError(t, err)
	return string(line)
}

func TestGeminiBatchEmbedder_SubmitUploadsOneLinePerImageAndCreatesTheJob(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	f := newFakeGemini(t)
	e := newTestEmbedder(t, f)

	images := []embedding.Image{
		{Key: "card-a", MIMEType: "image/png", Data: []byte("png-a")},
		{Key: "card-b", MIMEType: "image/jpeg", Data: []byte("jpeg-b")},
	}
	job, err := submitTestBatch(e, context.Background(), images)
	require.NoError(t, err)
	assert.Equal(t, "batches/job-1", job)

	lines := strings.Split(strings.TrimSpace(string(f.uploaded)), "\n")
	require.Len(t, lines, 2)
	assert.Contains(t, lines[0], `"output_dimensionality":1536`)
	assert.Contains(t, lines[0], `"mimeType":"image/png"`)

	for i, img := range images {
		var line batchLine
		require.NoError(t, json.Unmarshal([]byte(lines[i]), &line))
		assert.Equal(t, img.Key, line.Key)
		require.NotNil(t, line.Request.Content)
		require.Len(t, line.Request.Content.Parts, 1)
		assert.Equal(t, embedding.Dimensions, line.Request.OutputDimensionality)
		assert.Equal(t, img.MIMEType, line.Request.Content.Parts[0].InlineData.MIMEType)
		assert.Equal(t, img.Data, line.Request.Content.Parts[0].InlineData.Data)
	}
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	assert.Empty(t, entries)

	assert.Contains(t, f.createdAt, "files/input-1", "the job reads the uploaded file")
}

func TestGeminiBatchEmbedder_CollectReportsAnUnfinishedJobAsRunning(t *testing.T) {
	for _, state := range []string{"JOB_STATE_PENDING", "JOB_STATE_RUNNING"} {
		t.Run(state, func(t *testing.T) {
			f := newFakeGemini(t)
			f.jobState = state
			e := newTestEmbedder(t, f)

			outcome, err := e.Collect(context.Background(), "batches/job-1")
			require.NoError(t, err)
			assert.Equal(t, embedding.JobRunning, outcome.Status)
			assert.Empty(t, outcome.Vectors)
		})
	}
}

func TestGeminiBatchEmbedder_CollectReportsFailedJobsAsFailed(t *testing.T) {
	for _, state := range []string{"JOB_STATE_FAILED", "JOB_STATE_CANCELLED", "JOB_STATE_EXPIRED"} {
		t.Run(state, func(t *testing.T) {
			f := newFakeGemini(t)
			f.jobState = state
			e := newTestEmbedder(t, f)

			outcome, err := e.Collect(context.Background(), "batches/job-1")
			require.NoError(t, err)
			assert.Equal(t, embedding.JobFailed, outcome.Status)
			assert.Contains(t, outcome.Reason, state)
		})
	}
}

func TestGeminiBatchEmbedder_CollectReturnsNormalisedVectorsAndPerItemFailures(t *testing.T) {
	for _, state := range []string{"JOB_STATE_SUCCEEDED", "JOB_STATE_PARTIALLY_SUCCEEDED"} {
		t.Run(state, func(t *testing.T) {
			f := newFakeGemini(t)
			f.jobState = state
			f.results = strings.Join([]string{
				vectorResult(t, "card-a", axisVector(0, 2)),
				errorResult(t, "card-b", "image unreadable"),
				vectorResult(t, "card-c", make([]float32, 3)),
				vectorResult(t, "card-d", make([]float32, embedding.Dimensions)),
			}, "\n")
			e := newTestEmbedder(t, f)

			outcome, err := e.Collect(context.Background(), "batches/job-1")
			require.NoError(t, err)
			assert.Equal(t, embedding.JobSucceeded, outcome.Status)
			require.Len(t, outcome.Vectors, 1)
			assert.InDelta(t, 1, outcome.Vectors["card-a"][0], 1e-6, "the vector comes back unit length")
			assert.Equal(t, map[string]string{
				"card-b": "image unreadable",
				"card-c": "embedding has 3 values, want 1536",
				"card-d": "embedding is a zero vector",
			}, outcome.Failures)
		})
	}
}

func TestGeminiBatchEmbedder_CollectFailsAJobWithNoResultFile(t *testing.T) {
	f := newFakeGemini(t)
	f.jobState = "JOB_STATE_SUCCEEDED"
	f.noOutput = true
	e := newTestEmbedder(t, f)

	_, err := e.Collect(context.Background(), "batches/job-1")
	require.Error(t, err)
}

func TestGeminiBatchEmbedder_SubmitDeletesTheUploadWhenTheJobIsRefused(t *testing.T) {
	f := newFakeGemini(t)
	f.createStatus = http.StatusBadRequest
	e := newTestEmbedder(t, f)

	_, err := submitTestBatch(e, context.Background(), []embedding.Image{{Key: "card-a", MIMEType: "image/png", Data: []byte("png-a")}})
	require.ErrorContains(t, err, "Embedding submission failed")
	assert.True(t, f.deleted, "the input nobody will read is removed")
	var failure *embedding.SubmissionError
	require.ErrorAs(t, err, &failure)
	assert.True(t, failure.Rejected)
}

func TestGeminiBatchEmbedder_SubmitDoesNotResendOrDeletePossiblyAcceptedInput(t *testing.T) {
	f := newFakeGemini(t)
	f.createStatus = http.StatusServiceUnavailable
	e := newTestEmbedder(t, f)
	_, err := submitTestBatch(e, t.Context(), []embedding.Image{{Key: "card-a", MIMEType: "image/png", Data: []byte("png-a")}})
	require.Error(t, err)
	assert.Equal(t, 1, f.creates, "a failed response must not cause another paid create")
	assert.False(t, f.deleted, "the accepted job may still need its input")
	var classified *embedding.SubmissionError
	require.ErrorAs(t, err, &classified)
	require.NotNil(t, classified.Unwrap())
	assert.False(t, classified.Rejected)
}

func TestGeminiBatchEmbedder_SubmitPreservesCancellationAfterPossibleAcceptance(t *testing.T) {
	f := newFakeGemini(t)
	accepted := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ":asyncBatchEmbedContent") {
			_, err := io.Copy(io.Discard, r.Body)
			assert.NoError(t, err)
			close(accepted)
			<-r.Context().Done()
			return
		}
		f.serve(w, r)
	}))
	defer server.Close()
	t.Setenv("GOOGLE_GEMINI_BASE_URL", server.URL)
	e, err := NewGeminiBatchEmbedder(t.Context(), "test-key", "gemini-embedding-2")
	require.NoError(t, err)
	input, err := e.Prepare(t.Context(), []embedding.Image{{Key: "card-a", MIMEType: "image/png", Data: []byte("png-a")}})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	finished := make(chan error, 1)
	go func() { _, err := e.Submit(ctx, embedding.Submission{InputName: input}); finished <- err }()
	select {
	case <-accepted:
	case <-time.After(5 * time.Second):
		t.Fatal("create did not reach the provider")
	}
	cancel()
	select {
	case err := <-finished:
		assert.ErrorIs(t, err, context.Canceled)
		var failure *embedding.SubmissionError
		require.ErrorAs(t, err, &failure)
		assert.False(t, f.deleted)
	case <-time.After(5 * time.Second):
		t.Fatal("create did not stop after cancellation")
	}
}

func TestGeminiBatchEmbedder_SubmitKeepsTheUploadOnceTheJobExists(t *testing.T) {
	f := newFakeGemini(t)
	e := newTestEmbedder(t, f)

	_, err := submitTestBatch(e, context.Background(), []embedding.Image{{Key: "card-a", MIMEType: "image/png", Data: []byte("png-a")}})
	require.NoError(t, err)
	assert.False(t, f.deleted, "the job still reads its input, so it must stay")
}

func TestGeminiBatchEmbedder_SubmitReportsTheRefusalWhenTheCleanupFails(t *testing.T) {
	f := newFakeGemini(t)
	f.createStatus = http.StatusBadRequest
	f.deleteStatus = http.StatusNotFound
	e := newTestEmbedder(t, f)

	_, err := submitTestBatch(e, context.Background(), []embedding.Image{{Key: "card-a", MIMEType: "image/png", Data: []byte("png-a")}})
	var failure *embedding.SubmissionError
	require.ErrorAs(t, err, &failure)
	var refusal genai.APIError
	require.ErrorAs(t, ungerr.Unwrap(failure.Cause), &refusal)
	assert.Equal(t, http.StatusBadRequest, refusal.Code)
	assert.Contains(t, refusal.Message, "create refused")
	assert.NotContains(t, refusal.Message, "delete refused")
	assert.True(t, f.deleted)
}

func newTestImageEmbedder(t *testing.T, srv *httptest.Server) *GeminiImageEmbedder {
	t.Helper()
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{
		APIKey:      "test-key",
		Backend:     genai.BackendGeminiAPI,
		HTTPOptions: genai.HTTPOptions{BaseURL: srv.URL},
	})
	require.NoError(t, err)
	return &GeminiImageEmbedder{client: client, model: "gemini-embedding-2"}
}

func TestGeminiImageEmbedder_EmbedSendsOneImageAndNormalisesTheVector(t *testing.T) {
	var sent []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ = io.ReadAll(r.Body)
		values, err := json.Marshal(axisVector(3, 4))
		require.NoError(t, err)
		_, _ = w.Write([]byte(`{"embeddings":[{"values":` + string(values) + `}]}`))
	}))
	t.Cleanup(srv.Close)

	vector, err := newTestImageEmbedder(t, srv).Embed(context.Background(), "image/jpeg", []byte("jpeg-bytes"))

	require.NoError(t, err)
	require.Len(t, vector, embedding.Dimensions)
	assert.InDelta(t, 1, vector[3], 1e-6)
	assert.Contains(t, string(sent), `"outputDimensionality":1536`)
	assert.Contains(t, string(sent), `"mimeType":"image/jpeg"`)
}

func TestGeminiImageEmbedder_EmbedFailures(t *testing.T) {
	tests := map[string]http.HandlerFunc{
		"provider error": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "quota", http.StatusTooManyRequests) },
		"no embedding":   func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{"embeddings":[]}`)) },
		"short vector": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"embeddings":[{"values":[1,2,3]}]}`))
		},
	}
	for name, handler := range tests {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(handler)
			t.Cleanup(srv.Close)

			_, err := newTestImageEmbedder(t, srv).Embed(context.Background(), "image/jpeg", []byte("x"))

			assert.Error(t, err)
		})
	}
}

func TestGeminiImageEmbedder_EmbedStopsWhenTheCallerGivesUp(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, _ *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) }) // runs before srv.Close, which waits for the handler
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	t.Cleanup(cancel)

	start := time.Now()
	_, err := newTestImageEmbedder(t, srv).Embed(ctx, "image/jpeg", []byte("x"))

	assert.Error(t, err)
	assert.Less(t, time.Since(start), 5*time.Second)
}
