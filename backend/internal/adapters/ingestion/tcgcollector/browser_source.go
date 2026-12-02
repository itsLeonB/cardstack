package tcgcollector

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
	"github.com/itsLeonB/ungerr"

	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
)

const (
	// minGap spaces requests a few seconds apart, as a person browsing would.
	minGap = 3 * time.Second
)

// challengeMarkers mark Cloudflare's interstitial only, never the scripts on
// every normal page (ADR-0021).
var challengeMarkers = []string{"_cf_chl_opt", "<title>just a moment"}

// browserSource fetches pages through one visible Chrome. Its profile
// directory retains the existing profile. It never runs headless or tries to
// pass a challenge; an interstitial ends capture with a blocked-source error.
type browserSource struct {
	tab     context.Context
	closing context.Context
	abort   context.CancelFunc
	ready   bool
	gap     time.Duration

	mu   sync.Mutex // one request at a time
	last time.Time
}

// NewBrowserSource returns a PageSource that drives a visible Chrome with
// profileDir as its persistent profile. Chrome starts on the first Fetch. The
// returned func closes Chrome.
func NewBrowserSource(profileDir string) (PageSource, func()) {
	return newBrowserSource(profileDir)
}

func newBrowserSource(profileDir string) (*browserSource, func()) {
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.Flag("headless", false), chromedp.UserDataDir(profileDir))
	lifetime, abort := context.WithCancel(context.Background())
	alloc, cancelAlloc := chromedp.NewExecAllocator(lifetime, opts...)
	tab, cancelTab := chromedp.NewContext(alloc)
	closing, signalClose := context.WithCancel(context.Background())
	source := &browserSource{tab: tab, closing: closing, abort: abort, gap: minGap}
	var once sync.Once
	return source, func() {
		once.Do(func() {
			signalClose()
			source.mu.Lock()
			defer source.mu.Unlock()
			// Context cancellation kills Chrome; Browser.close releases the retained profile.
			if chromedp.FromContext(tab).Browser != nil && tab.Err() == nil {
				ctx, cancel := context.WithTimeout(tab, 5*time.Second)
				defer cancel()
				if err := chromedp.Cancel(ctx); err != nil {
					logger.Errorf("closing Collector browser: %v", err)
				}
			}
			abort()
			cancelTab()
			cancelAlloc()
		})
	}
}

// NewReadyBrowserSource checks the real browser and sandbox before worker admission.
// It loads only about:blank, never a live source page.
func NewReadyBrowserSource(ctx context.Context, profileDir string) (PageSource, func(), error) {
	source, closeBrowser := newBrowserSource(profileDir)
	source.mu.Lock()
	err := source.start(ctx)
	source.mu.Unlock()
	if err != nil {
		closeBrowser()
		return nil, nil, err
	}
	return source, closeBrowser, nil
}

// start runs under mu, so allocation cannot race with another request or close.
func (s *browserSource) start(ctx context.Context) (err error) {
	defer func() {
		if err != nil {
			err = ungerr.Wrap(err, "starting Collector browser; check Chrome, DISPLAY, persistent profile and host sandbox support")
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	if s.ready {
		return s.tab.Err()
	}
	guard, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	// The first Run must own the tab lifetime, not a request timeout's child context.
	stop := context.AfterFunc(guard, s.abort)
	err = chromedp.Do(s.tab)
	if !stop() && err == nil {
		err = guard.Err()
	}
	if err != nil {
		s.abort()
		return err
	}
	s.ready = true
	return nil
}

// Fetch returns the HTML of pageURL or a blocked-source error. It waits for
// the previous request to finish and for the gap to pass, and it never
// requests a ?page= URL.
func (s *browserSource) Fetch(ctx context.Context, pageURL string) ([]byte, error) {
	if err := checkPageURL(pageURL); err != nil {
		return nil, err
	}

	ctx, cancelRequest := context.WithCancel(ctx)
	defer cancelRequest()
	stopClose := context.AfterFunc(s.closing, cancelRequest)
	defer stopClose()

	s.mu.Lock()
	defer s.mu.Unlock()

	if err := s.closing.Err(); err != nil {
		return nil, err
	}
	if err := s.pace(ctx); err != nil {
		return nil, err
	}

	if err := s.start(ctx); err != nil {
		return nil, err
	}
	request, cancel := context.WithTimeout(s.tab, time.Minute)
	defer cancel()
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	defer func() { s.last = time.Now() }()
	if _, err := chromedp.Run(request, chromedp.Navigate(pageURL)); err != nil {
		return nil, ungerr.Wrapf(err, "loading %s", pageURL)
	}

	page, err := chromedp.Run(request, chromedp.OuterHTML("html"))
	if err != nil {
		return nil, ungerr.Wrapf(err, "reading %s", pageURL)
	}

	if isChallenge(page) {
		return nil, &BlockedSourceError{}
	}
	return []byte(page), nil
}

// pace waits until the gap has passed since the last capture attempt.
func (s *browserSource) pace(ctx context.Context) error {
	return sleepCtx(ctx, time.Until(s.last.Add(s.gap)))
}

// checkPageURL refuses ?page= URLs: robots.txt bars them and no page we need
// uses them.
func checkPageURL(pageURL string) error {
	parsed, err := url.Parse(pageURL)
	if err != nil {
		return ungerr.Wrapf(err, "parsing page URL %s", pageURL)
	}

	if parsed.Query().Has("page") {
		return ungerr.Unknownf("refusing %s: ?page= URLs are barred by robots.txt", pageURL)
	}

	return nil
}

func isChallenge(page string) bool {
	lower := strings.ToLower(page)
	for _, marker := range challengeMarkers {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	return false
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ungerr.Wrap(ctx.Err(), "waiting between requests")
	case <-timer.C:
		return nil
	}
}
