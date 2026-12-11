package pokemonasia

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	ezzerolog "github.com/itsLeonB/ezutil/v2/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

// testClient builds a client pointed at an httptest.Server with an
// unrestricted rate limiter — tests must not pay client.go's real-world
// politeness delay.
func testClient(t *testing.T, handler http.HandlerFunc) *client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	return &client{baseURL: server.URL, httpClient: server.Client(), limiter: rate.NewLimiter(rate.Inf, 0)}
}

func TestClient_ExpansionListPage(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/card-search/", r.URL.Path)
		assert.Equal(t, "2", r.URL.Query().Get("pageNo"))
		_, _ = w.Write([]byte(expansionListFixture))
	})

	doc, raw, err := c.expansionListPage(context.Background(), 2)
	require.NoError(t, err)
	assert.NotEmpty(t, raw)
	assert.Len(t, parseExpansionListings(doc), 2)
}

func TestClient_ResultsPage(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/card-search/list/", r.URL.Path)
		assert.Equal(t, "MA1", r.URL.Query().Get("expansionCodes"))
		assert.Equal(t, "all", r.URL.Query().Get("regulation"))
		assert.Equal(t, "all", r.URL.Query().Get("cardType"))
		_, _ = w.Write([]byte(resultsPageFixture))
	})

	doc, _, err := c.resultsPage(context.Background(), "MA1", 1)
	require.NoError(t, err)
	assert.Equal(t, []string{"16488", "16489"}, parseResultCardIDs(doc))
}

func TestClient_RarityResultsPage(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/card-search/list/", r.URL.Path)
		assert.Equal(t, "MA1", r.URL.Query().Get("expansionCodes"))
		assert.Equal(t, "15", r.URL.Query()["rarity[]"][0])
		assert.Equal(t, "all", r.URL.Query().Get("cardType"))
		assert.Equal(t, "2", r.URL.Query().Get("pageNo"))
		_, _ = w.Write([]byte(resultsPageFixture))
	})

	doc, _, err := c.rarityResultsPage(context.Background(), "MA1", "15", 2)
	require.NoError(t, err)
	assert.Equal(t, []string{"16488", "16489"}, parseResultCardIDs(doc))
}

func TestClient_CardDetail(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "/card-search/detail/16488/", r.URL.Path)
		_, _ = w.Write([]byte(pokemonDetailFixture))
	})

	doc, raw, err := c.cardDetail(context.Background(), "16488")
	require.NoError(t, err)
	assert.Equal(t, []byte(pokemonDetailFixture), raw, "raw must be the exact response bytes")
	detail := parseCardDetail(doc)
	assert.Equal(t, "Mega Venusaur ex", detail.Name)
}

func TestClient_Get_FailureDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name         string
		status       int
		body         string
		shortBody    bool
		wantMarkers  string
		limitReached bool
	}{
		{"forbidden", http.StatusForbidden, "Access Denied by CloudFront; token=body-secret", false, "[access denied cloudfront]", false},
		{"bounded body", http.StatusForbidden, "Cloudflare" + strings.Repeat("x", 8192) + "captcha", false, "[cloudflare]", true},
		{"body read error", http.StatusForbidden, "Request Blocked", true, "[request blocked]", false},
		{"success", http.StatusOK, "<html>ok</html>", false, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			logs := new(bytes.Buffer)
			previousLogger := logger.Global
			logger.Global = ezzerolog.NewZerologAdapter(logs)
			t.Cleanup(func() { logger.Global = previousLogger })
			requests := 0
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				requests++
				w.Header().Set("Server", "test-source")
				w.Header().Set("X-Cache", "Error from cloudfront")
				w.Header().Set("Retry-After", "60")
				w.Header().Set("Set-Cookie", "session=cookie-secret")
				w.Header().Set("X-Api-Key", "header-secret")
				w.Header().Set("Location", "/challenge?token=redirect-secret")
				if tc.shortBody {
					w.Header().Set("Content-Length", "1000")
				}
				w.WriteHeader(tc.status)
				_, err := w.Write([]byte(tc.body))
				assert.NoError(t, err)
			})

			_, raw, err := c.cardDetail(t.Context(), "20007")
			require.Equal(t, 1, requests, "diagnostics must not add requests or retry a 403")
			if tc.status == http.StatusOK {
				require.NoError(t, err)
				assert.Equal(t, tc.body, string(raw))
				assert.Empty(t, logs.String())
				return
			}
			require.ErrorContains(t, err, "unexpected status 403 for /card-search/detail/20007/")
			require.Empty(t, logs.String(), "the client must return diagnostics without logging the failure")
			ingester := &Ingester{}
			ingester.recordFailure(IngestFailure{CardID: "20007", Stage: "fetching card detail", Err: err})
			var output struct {
				Message string `json:"message"`
			}
			require.NoError(t, json.Unmarshal(logs.Bytes(), &output))
			assert.Contains(t, output.Message, "[DEBUG-asia-http]")
			assert.Contains(t, output.Message, `path="/card-search/detail/20007/" status=403`)
			assert.Contains(t, output.Message, `Server="test-source"`)
			assert.Contains(t, output.Message, `X-Cache="Error from cloudfront"`)
			assert.Contains(t, output.Message, `Retry-After="60"`)
			assert.Contains(t, output.Message, "markers="+tc.wantMarkers)
			assert.Contains(t, output.Message, fmt.Sprintf("body_limit_reached=%t body_read_error=%t", tc.limitReached, tc.shortBody))
			for _, secret := range []string{"body-secret", "cookie-secret", "header-secret", "redirect-secret", "Set-Cookie", "X-Api-Key", "Location"} {
				assert.NotContains(t, output.Message, secret)
			}
		})
	}
}

func TestClient_Get_ServerError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})

	_, _, err := c.cardDetail(context.Background(), "1")
	assert.Error(t, err)
}

func TestClient_Get_TooManyRequests(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})

	_, _, err := c.cardDetail(context.Background(), "1")
	assert.Error(t, err, "a 429 must surface as an error, not be silently swallowed")
}
