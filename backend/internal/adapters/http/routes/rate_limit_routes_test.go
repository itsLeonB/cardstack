package routes

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/ratelimit"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Each tier has a different burst so a test can tell which bucket answered.
// Refills are one token a second (general) or every two seconds (search,
// facets), so nothing comes back while a test runs unless it moves the clock.
var tightLimits = config.RateLimit{
	User:   config.Tier{PerMinute: 60, Burst: 4},
	Search: config.Tier{PerMinute: 30, Burst: 2},
	Facets: config.Tier{PerMinute: 30, Burst: 1},
	Shared: config.Tier{PerMinute: 60, Burst: 2},
}

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newRateLimitedAPI(t *testing.T) (testAPI, *fakeClock) {
	t.Helper()
	clock := &fakeClock{now: time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)}
	return newTestAPIWithLimits(t, ratelimit.NewLimits(tightLimits, clock.Now)), clock
}

// assertRateLimited checks the whole 429 contract: the status, a whole-second
// Retry-After hint, and a fixed body that says nothing about the caller.
func assertRateLimited(t *testing.T, resp *httptest.ResponseRecorder, retryAfter string, msgAndArgs ...any) {
	t.Helper()
	require.Equal(t, http.StatusTooManyRequests, resp.Code, append([]any{resp.Body.String()}, msgAndArgs...)...)
	assert.Equal(t, retryAfter, resp.Header().Get("Retry-After"), msgAndArgs...)

	var body struct {
		Status int    `json:"status"`
		Title  string `json:"title"`
		Detail string `json:"detail"`
	}
	require.NoError(t, json.Unmarshal(resp.Body.Bytes(), &body))
	assert.Equal(t, http.StatusTooManyRequests, body.Status)
	assert.Equal(t, "Too Many Requests", body.Title)
	assert.Equal(t, "too many requests, retry later", body.Detail)
}

func TestRateLimit_SignedInCallerIsLimitedPerUser(t *testing.T) {
	api, clock := newRateLimitedAPI(t)
	auth := bearer(api.newUserToken(t))

	for i := range tightLimits.User.Burst {
		assert.Equal(t, http.StatusOK, api.Get("/collections", auth).Code, "request %d is under the limit", i+1)
	}
	assertRateLimited(t, api.Get("/collections", auth), "1", "over the limit")
	assertRateLimited(t, api.Get("/catalog/series", auth), "1", "the general bucket covers guest-allowed routes too")

	clock.advance(time.Second)
	assert.Equal(t, http.StatusOK, api.Get("/collections", auth).Code, "one token is back after the hinted wait")
	assertRateLimited(t, api.Get("/collections", auth), "1", "and only one")
}

func TestRateLimit_SearchAndFacetsHaveTheirOwnTighterBuckets(t *testing.T) {
	api, clock := newRateLimitedAPI(t)
	auth := bearer(api.newUserToken(t))

	for i := range tightLimits.Search.Burst {
		assert.Equal(t, http.StatusOK, api.Get("/catalog/cards?name=rate", auth).Code, "search %d", i+1)
	}
	assertRateLimited(t, api.Get("/catalog/cards?name=rate", auth), "2", "search is over its own limit")

	for i := range tightLimits.Facets.Burst {
		assert.Equal(t, http.StatusOK, api.Get("/catalog/facets?name=rate", auth).Code, "facets %d", i+1)
	}
	assertRateLimited(t, api.Get("/catalog/facets?name=rate", auth), "2", "facets are over their own limit")

	for i := range tightLimits.User.Burst {
		assert.Equal(t, http.StatusOK, api.Get("/collections", auth).Code, "general request %d: search and facets did not spend it", i+1)
	}

	clock.advance(2 * time.Second)
	assert.Equal(t, http.StatusOK, api.Get("/catalog/cards?name=rate", auth).Code, "search recovers")
	assert.Equal(t, http.StatusOK, api.Get("/catalog/facets?name=rate", auth).Code, "facets recover")
}

func TestRateLimit_UsersDoNotShareAnAllowance(t *testing.T) {
	api, _ := newRateLimitedAPI(t)
	first := bearer(api.newUserToken(t))
	second := bearer(api.newUserToken(t))

	for range tightLimits.User.Burst {
		require.Equal(t, http.StatusOK, api.Get("/collections", first).Code)
	}
	assertRateLimited(t, api.Get("/collections", first), "1")

	assert.Equal(t, http.StatusOK, api.Get("/collections", second).Code, "the first user's traffic must not spend the second's allowance")
}

func TestRateLimit_GuestsAreNotLimitedPerUser(t *testing.T) {
	api, _ := newRateLimitedAPI(t)

	for i := range tightLimits.User.Burst + tightLimits.Search.Burst + 1 {
		assert.Equal(t, http.StatusOK, api.Get("/catalog/cards?name=rate").Code, "guest search %d", i+1)
	}
}

// TestRateLimit_SharedPagesAreLimitedPerClientNotPerUser: a shared page is
// limited by the caller's address, guest or signed in, on its own bucket.
func TestRateLimit_SharedPagesAreLimitedPerClientNotPerUser(t *testing.T) {
	api, _ := newRateLimitedAPI(t)
	path := "/shared/no-such-user-00000/no-such-binder-00000"

	for i := range tightLimits.Shared.Burst {
		assert.Equal(t, http.StatusNotFound, api.Get(path).Code, "shared request %d is served", i+1)
	}
	assertRateLimited(t, api.Get("/shared/no-such-user/inventory/no-such-link/entries"), "1", "inventory uses the same shared allowance")
	assertRateLimited(t, api.Get(path), "1", "a guest over the shared allowance")
	assertRateLimited(t, api.Get(path, bearer(api.newUserToken(t))), "1", "a signed-in caller from the same address shares the allowance")
}

func TestRateLimit_InventorySearchAndFacetsShareTheTighterBuckets(t *testing.T) {
	api, _ := newRateLimitedAPI(t)
	auth := bearer(api.newUserToken(t))

	assert.Equal(t, http.StatusOK, api.Get("/inventory/cards?name=rate", auth).Code)
	assert.Equal(t, http.StatusOK, api.Get("/catalog/cards?name=rate", auth).Code)
	assertRateLimited(t, api.Get("/inventory/cards?name=rate", auth), "2", "inventory search spends the search bucket")

	assert.Equal(t, http.StatusOK, api.Get("/inventory/cards/facets", auth).Code)
	assertRateLimited(t, api.Get("/catalog/facets", auth), "2", "inventory facets spend the facets bucket")
}
