// Package catalogrunner provides the private HTTP trigger for catalog commands.
package catalogrunner

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/ungerr"
)

type Client struct {
	origin, token string
	http          *http.Client
}

func NewClient(origin, token string) *Client {
	return &Client{origin: origin, token: token, http: &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

func (c *Client) Start(ctx context.Context, req dto.CatalogRunDispatch) (bool, error) {
	origin, err := url.Parse(c.origin)
	if err != nil || c.token == "" || origin == nil || origin.Host == "" || origin.User != nil || origin.RawQuery != "" || origin.Fragment != "" || (origin.Path != "" && origin.Path != "/") || (origin.Scheme != "http" && origin.Scheme != "https") || strings.TrimSpace(c.origin) != c.origin {
		return false, apperr.ServiceUnavailableError("Catalog worker is not configured")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimSuffix(c.origin, "/")+"/internal/catalog-runs/"+req.ID.String()+"/start", nil)
	if err != nil {
		logger.Errorf("catalog run %s: building worker request failed: %v", req.ID, err)
		return false, ungerr.Unknown("Cannot build catalog worker request")
	}
	request.Header.Set("Authorization", "Bearer "+c.token)
	request.Header.Set("Idempotency-Key", req.DispatchID.String())
	response, err := c.http.Do(request)
	if err != nil {
		logger.Errorf("catalog run %s: worker transport failed: %v", req.ID, err)
		return false, apperr.ServiceUnavailableError("Catalog worker did not confirm acceptance")
	}
	defer func() {
		if err := response.Body.Close(); err != nil {
			logger.Errorf("catalog run %s: closing worker response failed: %v", req.ID, err)
		}
	}()
	switch response.StatusCode {
	case http.StatusAccepted:
		return true, nil
	case http.StatusConflict:
		return false, nil
	default:
		return false, apperr.ServiceUnavailableError("Catalog worker did not accept the run")
	}
}
