package handler

import (
	"math"
	"net/http"
	"testing"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/google/uuid"
	authpkg "github.com/itsLeonB/cardstack/backend/internal/adapters/http/auth"
	httpapi "github.com/itsLeonB/cardstack/backend/internal/adapters/http/huma"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/stretchr/testify/assert"
)

// newTestCollectionHandler registers the routes behind a stub guard that
// stashes a fixed profile ID, standing in for authpkg.Guard (which needs a verified token and
// a database). With guarded false, no claims are stashed.
func newTestCollectionHandler(t *testing.T, guarded bool) humatest.TestAPI {
	t.Helper()

	svc := mocks.NewMockCollectionService(t)
	profileID := uuid.New()
	_, api := humatest.New(t, httpapi.NewConfig())

	var mw []func(huma.Context, func(huma.Context))
	if guarded {
		mw = append(mw, func(ctx huma.Context, next func(huma.Context)) {
			next(authpkg.WithCaller(ctx, authpkg.Caller{UserID: uuid.New(), ProfileID: profileID}))
		})
	}
	endpoint.RegisterAll(api, NewCollectionHandler(svc).Routes(), mw...)

	return api
}

func TestCollectionHandler_MissingSession(t *testing.T) {
	api := newTestCollectionHandler(t, false)

	resp := api.Get("/collections")
	assert.Equal(t, http.StatusUnauthorized, resp.Code, resp.Body.String())
}

func TestCollectionHandler_BlankTitle(t *testing.T) {
	api := newTestCollectionHandler(t, true)

	resp := api.Post("/collections", map[string]any{"title": " \t "})
	assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())

	resp = api.Put("/collections/"+uuid.NewString(), map[string]any{"title": " "})
	assert.Equal(t, http.StatusBadRequest, resp.Code, resp.Body.String())
}

func TestCollectionHandler_InvalidCollectionID(t *testing.T) {
	api := newTestCollectionHandler(t, true)

	assert.Equal(t, http.StatusUnprocessableEntity, api.Get("/collections/nope").Code)
	assert.Equal(t, http.StatusUnprocessableEntity, api.Put("/collections/nope", map[string]any{"title": "T"}).Code)
	assert.Equal(t, http.StatusUnprocessableEntity, api.Delete("/collections/nope").Code)
}

func TestCollectionHandler_MaxCardCountOverflow(t *testing.T) {
	api := newTestCollectionHandler(t, true)

	resp := api.Post("/collections", map[string]any{"title": "T", "maxCardCount": math.MaxInt32 + 1})
	assert.Equal(t, http.StatusUnprocessableEntity, resp.Code, resp.Body.String())
}
