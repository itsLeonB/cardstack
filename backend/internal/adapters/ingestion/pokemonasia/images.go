package pokemonasia

import (
	"context"
	"errors"

	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
)

// maxImageBytes caps a downloaded image. The address comes from scraped
// markup, so the cap bounds what a hostile or broken response can make us
// buffer and upload; real card scans are far smaller.
const maxImageBytes = 10 << 20

// maxImageRedirects bounds how many same-host redirects an image download follows.
const maxImageRedirects = 3

// allowedImageTypes are the sniffed content types we host. SVG is excluded on
// purpose: it can carry script, and http.DetectContentType never reports it.
var allowedImageTypes = map[string]bool{
	"image/png":  true,
	"image/jpeg": true,
	"image/gif":  true,
	"image/webp": true,
}

// Card source keys append the content hash to this prefix; set keys use the row ID.
// Neither can share the writable staging key of an outstanding Admin upload.
func cardImageKey(id uuid.UUID) string { return "cards/" + id.String() + "/source" }

func expansionSetImageKey(id uuid.UUID) string { return "expansion-sets/" + id.String() }

// imageFetcher downloads one image address, so a row's source decides which host it may come from.
type imageFetcher func(ctx context.Context, rawURL string) ([]byte, string, error)

// Set logos and TCG Collector's card images come from its CDN, not the Asia
// host, so they share this allowed host and client (ticket 03, ADR-0016).
const (
	logoScheme = "https"
	logoHost   = "static.tcgcollector.com"
)

// expansionSetLogoKey is kept apart from expansionSetImageKey so the logo and the cover never share a key.
func expansionSetLogoKey(id uuid.UUID) string { return "expansion-set-logos/" + id.String() }

// newImageClient builds the HTTP client for image downloads. It is separate
// from the page client so it can refuse any redirect that leaves the source
// host, which would otherwise sidestep the allow-list.
func newImageClient(scheme, host string) *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > maxImageRedirects {
				return &objectstore.ImageError{Message: fmt.Sprintf("stopped after %d redirects", maxImageRedirects), Permanent: true}
			}
			return checkImageURL(req.URL, scheme, host)
		},
	}
}

// checkImageURL accepts only absolute addresses on the one known source host,
// over scheme (https in production).
func checkImageURL(u *url.URL, scheme, host string) error {
	if u.Scheme != scheme {
		return &objectstore.ImageError{Message: fmt.Sprintf("image address must use %s, got scheme %q", scheme, u.Scheme), Permanent: true}
	}
	if u.User != nil || !strings.EqualFold(u.Host, host) {
		return &objectstore.ImageError{Message: fmt.Sprintf("image host %q is not the source host", u.Host), Permanent: true}
	}
	return nil
}

// fetchImage downloads one image from the source host. It returns the bytes
// and the content type sniffed from them: the response's own Content-Type is
// not trusted. Anything off the source host, over maxImageBytes, or not a
// recognised raster image is an error, so nothing bad reaches the bucket.
func (c *client) fetchImage(ctx context.Context, rawURL string) ([]byte, string, error) {
	return c.fetchFrom(ctx, rawURL, c.imageScheme, c.imageHost, c.imageClient)
}

// fetchLogo downloads a set logo, which may come only from the TCG Collector CDN.
// fetchTCGCollector downloads an image from TCG Collector's CDN, the one host
// its set logos and card images may come from.
func (c *client) fetchTCGCollector(ctx context.Context, rawURL string) ([]byte, string, error) {
	return c.fetchFrom(ctx, rawURL, logoScheme, logoHost, c.logoClient)
}

func (c *client) fetchFrom(ctx context.Context, rawURL, scheme, host string, hc *http.Client) ([]byte, string, error) {
	base, err := url.Parse(c.baseURL)
	if err != nil {
		return nil, "", fmt.Errorf("parsing base address: %w", err)
	}
	ref, err := url.Parse(rawURL)
	if err != nil || rawURL == "" {
		return nil, "", &objectstore.ImageError{Message: "invalid image address", Permanent: true}
	}
	target := base.ResolveReference(ref)
	if err := checkImageURL(target, scheme, host); err != nil {
		return nil, "", err
	}

	if err := c.limiter.Wait(ctx); err != nil {
		return nil, "", fmt.Errorf("waiting for rate limiter: %w", err)
	}

	reqCtx, cancel := context.WithTimeout(ctx, requestTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, "", fmt.Errorf("building image request: %w", err)
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("requesting image: %w", err)
	}
	defer func() {
		if err := resp.Body.Close(); err != nil {
			logger.Errorf("closing image response body: %v", err)
		}
	}()

	if resp.StatusCode != http.StatusOK {
		state := ""
		if resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone {
			state = "missing"
		}
		return nil, "", &objectstore.ImageError{State: state, Message: fmt.Sprintf("unexpected status %d for image", resp.StatusCode), Permanent: resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout && resp.StatusCode != http.StatusTooManyRequests, RetryAfter: parseRetryAfter(resp.Header.Get("Retry-After"))}
	}
	if resp.ContentLength > maxImageBytes {
		return nil, "", &objectstore.ImageError{Message: "image exceeds the size limit", Permanent: true}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxImageBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("reading image body: %w", err)
	}
	if len(body) > maxImageBytes {
		return nil, "", &objectstore.ImageError{Message: "image exceeds the size limit", Permanent: true}
	}

	contentType := http.DetectContentType(body)
	if !allowedImageTypes[contentType] {
		return nil, "", &objectstore.ImageError{Message: "content is not a supported image", Permanent: true, State: "invalid"}
	}
	return body, contentType, nil
}

// hostImage copies the image at sourceURL into the object store under key.
func (in *Ingester) hostImage(ctx context.Context, fetch imageFetcher, key, sourceURL string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, contentType, err := fetch(ctx, sourceURL)
	if err != nil {
		return &apperr.CatalogPartialError{Err: fmt.Errorf("downloading %s: %w", sourceURL, err)}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := in.store.Put(ctx, key, contentType, body); err != nil {
		return &apperr.CatalogPartialError{Err: fmt.Errorf("uploading %s: %w", key, err)}
	}
	in.imagesHosted.Add(1)
	return nil
}

// A source filter keeps manual ingestion source-limited; catalog hosting can use all confirmed links.
// Failures preserve the working image and remain in the ingestion summary.
func (in *Ingester) hostCardImage(ctx context.Context, card entity.Card, expansionCode, siteCardID, source string) {
	if in.store == nil {
		return
	}
	db, err := in.cards.GetGormInstance(ctx)
	if err != nil {
		in.recordImageFailure(ctx, IngestFailure{ExpansionCode: expansionCode, CardID: siteCardID, Stage: "hosting card image", Err: err})
		return
	}
	row, err := in.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{BaseEntity: crud.BaseEntity{ID: card.ID}}})
	if err == nil && !row.IsZero() && row.UpdatedBy != entity.SourceAdmin {
		_, err = service.NewCardImageService(in.transactor, in.cards, in, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db))).Refresh(ctx, dto.CardImageRefresh{CardID: row.ID, Source: source})
	}
	if err != nil {
		in.recordImageFailure(ctx, IngestFailure{ExpansionCode: expansionCode, CardID: siteCardID, Stage: "hosting card image", Err: err})
	}
}

// NewCardImageReader uses the same host allowlists and placeholder checks as hosting.
func NewCardImageReader(requestInterval time.Duration) service.CardImageReader {
	return newClient(requestInterval)
}

func (in *Ingester) FetchCardImage(ctx context.Context, card entity.Card) (dto.SourceCardImage, error) {
	return in.client.FetchCardImage(ctx, card)
}

func (c *client) FetchCardImage(ctx context.Context, card entity.Card) (dto.SourceCardImage, error) {
	// The upstream address, not Admin metadata ownership, selects its allow-listed host.
	fetch := c.fetchImage
	source := entity.SourcePokemonAsia
	if u, err := url.Parse(card.SourceImageURL); err == nil && strings.EqualFold(u.Host, logoHost) {
		fetch = c.fetchTCGCollector
		source = entity.SourceTCGCollector
	}
	body, contentType, err := fetch(ctx, card.SourceImageURL)
	if err != nil {
		return dto.SourceCardImage{}, err
	}
	if err := validateCardImage(body, card.SourceImageURL); err != nil {
		return dto.SourceCardImage{}, err
	}
	version := fmt.Sprintf("%x", sha256.Sum256(body))
	return dto.SourceCardImage{Source: source, Body: body, ContentType: contentType, Version: version, Key: cardImageKey(card.ID) + "/" + version}, nil
}

func (in *Ingester) StoreCardImage(ctx context.Context, image dto.SourceCardImage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := in.store.Put(ctx, image.Key, image.ContentType, image.Body); err != nil {
		return err
	}
	in.imagesHosted.Add(1)
	return nil
}

// HostExpansionSetCover uses the source image safety and key rules shared with manual hosting.
// The caller owns the row lock and saves only derived image fields.
func (in *Ingester) HostExpansionSetCover(ctx context.Context, set entity.ExpansionSet) (string, error) {
	if set.ImageKey != "" {
		return set.ImageKey, nil
	}
	if !ownedByAsia(set.UpdatedBy) || set.SourceImageURL == "" {
		return "", nil
	}
	if in.store == nil {
		return "", ungerr.Unknownf("image store is not configured")
	}
	key := expansionSetImageKey(set.ID)
	if err := in.hostImage(ctx, in.client.fetchImage, key, set.SourceImageURL); err != nil {
		return "", err
	}
	return key, nil
}

func (in *Ingester) hostSetCover(ctx context.Context, set entity.ExpansionSet, expansionCode string) {
	if in.store == nil {
		return
	}
	err := in.transactor.WithinTransaction(ctx, func(ctx context.Context) error {
		row, err := in.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: set.ID}}, ForUpdate: true})
		if err != nil {
			return err
		}
		if row.IsZero() || !ownedByAsia(row.UpdatedBy) || row.ImageKey != "" || row.SourceImageURL == "" {
			return nil
		}
		key, err := in.HostExpansionSetCover(ctx, row)
		if err != nil {
			return err
		}
		row.ImageKey = key
		_, err = in.sets.Update(ctx, row)
		return err
	})
	if err != nil {
		in.recordImageFailure(ctx, IngestFailure{ExpansionCode: expansionCode, Stage: "hosting expansion set cover", Err: err})
	}
}

// hostSetLogo hosts a set's logo under its own key, once. The save reloads the row, because
// the caller's copy predates the cover pass in the same run and a whole-row Update would
// write its stale image key back.
func (in *Ingester) hostSetLogo(ctx context.Context, set entity.ExpansionSet, expansionCode string) {
	if in.store == nil || set.LogoKey != "" || set.SourceLogoURL == "" {
		return
	}
	key := expansionSetLogoKey(set.ID)
	err := in.hostAndSave(ctx, IngestFailure{ExpansionCode: expansionCode}, "expansion set logo", key, set.SourceLogoURL, in.client.fetchTCGCollector, func() error {
		row, err := in.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{BaseEntity: crud.BaseEntity{ID: set.ID}}})
		if err != nil {
			return err
		}
		if row.IsZero() {
			return ungerr.Unknownf("expansion set %s was removed before its logo key was saved", expansionCode)
		}
		row.LogoKey = key
		_, err = in.sets.Update(ctx, row)
		return err
	})
	outcome := "Newly hosted"
	if err != nil {
		outcome = "Failed"
		var imageErr *objectstore.ImageError
		if errors.As(err, &imageErr) && (imageErr.State == "missing" || imageErr.State == "invalid") {
			outcome = "Missing"
		}
	}
	service.RecordCatalogAsset(ctx, "Expansion Set logos", outcome)
}

// hostAndSave copies sourceURL to key, then runs save to persist the key.
// base carries the failure's identifiers; a failure at either step is
// recorded with Stage "hosting <what>" or "saving <what> key".
func (in *Ingester) hostAndSave(ctx context.Context, base IngestFailure, what, key, sourceURL string, fetch imageFetcher, save func() error) error {
	if err := in.hostImage(ctx, fetch, key, sourceURL); err != nil {
		base.Stage, base.Err = "hosting "+what, err
		in.recordImageFailure(ctx, base)
		return err
	}
	if err := save(); err != nil {
		base.Stage, base.Err = "saving "+what+" key", err
		in.recordImageFailure(ctx, base)
		return err
	}
	return nil
}

func (in *Ingester) failureCount() int {
	in.failuresMu.Lock()
	defer in.failuresMu.Unlock()
	return len(in.failures)
}

// recordImageFailure records f unless ctx was canceled: a Ctrl+C is the
// caller stopping the run, not an image that needs a retry.
func (in *Ingester) recordImageFailure(ctx context.Context, f IngestFailure) {
	if ctx.Err() != nil {
		return
	}
	in.recordFailure(f)
}
