package catalogrunner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClientRejectsRedirectWithoutForwardingSecret(t *testing.T) {
	var forwarded atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { forwarded.Add(1) }))
	defer destination.Close()
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, "Bearer private-token", r.Header.Get("Authorization"))
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer origin.Close()
	accepted, err := NewClient(origin.URL, "private-token").Start(t.Context(), dto.CatalogRunDispatch{ID: uuid.New(), DispatchID: uuid.New()})
	require.Error(t, err)
	assert.False(t, accepted)
	assert.Zero(t, forwarded.Load())
	assert.NotContains(t, err.Error(), "private-token")
}

func TestClientBoundsCanceledRequestAndRedactsResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		cancel bool
	}{{"private response", false}, {"canceled transport", true}} {
		t.Run(tc.name, func(t *testing.T) {
			origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.cancel {
					<-r.Context().Done()
					return
				}
				http.Error(w, "private-token private-upstream-body", http.StatusInternalServerError)
			}))
			defer origin.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Millisecond)
			defer cancel()
			accepted, err := NewClient(origin.URL, "private-token").Start(ctx, dto.CatalogRunDispatch{ID: uuid.New(), DispatchID: uuid.New()})
			require.Error(t, err)
			assert.False(t, accepted)
			assert.NotContains(t, err.Error(), "private-token")
			assert.NotContains(t, err.Error(), "private-upstream-body")
		})
	}
}

func TestClientRequiresConfiguredBareOriginAndToken(t *testing.T) {
	for _, tc := range []struct{ name, origin, token string }{
		{"missing origin", "", "secret"},
		{"missing token", "https://worker.example.test", ""},
		{"URL credentials", "https://user:secret@worker.example.test", "secret"},
		{"path", "https://worker.example.test/command", "secret"},
		{"scheme", "file:///private", "secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			accepted, err := NewClient(tc.origin, tc.token).Start(t.Context(), dto.CatalogRunDispatch{ID: uuid.New(), DispatchID: uuid.New()})
			require.Error(t, err)
			assert.False(t, accepted)
			assert.NotContains(t, err.Error(), "secret")
		})
	}
	worker := NewWorker(t.Context(), nil, nil, "")
	req := httptest.NewRequest(http.MethodPost, "/internal/catalog-runs/"+uuid.NewString()+"/start", nil)
	req.Header.Set("Authorization", "Bearer ")
	response := httptest.NewRecorder()
	worker.Handler().ServeHTTP(response, req)
	assert.Equal(t, http.StatusUnauthorized, response.Code, "an unset worker token must never permit work")
}
