package pokemonasia

import (
	"context"

	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/core/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/domain/catalogidentity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
)

const (
	// gameSlug/gameName identify the single Game row this ingester
	// find-or-creates on every run — the same row ticket 03's TCGDex
	// ingester created (see the plan's "Upsert strategy" decision).
	gameSlug = "pokemon-tcg"
	gameName = "Pokémon TCG"

	// localeCode is fixed: this ingester only ever scrapes the Indonesian
	// locale of the site (ticket scope).
	localeCode = "id"

	// maxConcurrency bounds concurrent card-detail fetches. See client.go's
	// requestInterval for the shared rate limit all requests go through
	// regardless of this cap.
	maxConcurrency = 5
)

// targetSeries is the closed set of Series (the site's own span.series
// label text) this ingester covers — see the ticket's "every Indonesian
// print edition across all four Series" scope.
var targetSeries = map[string]bool{
	"Evolusi Mega":     true,
	"Scarlet & Violet": true,
	"Pedang & Perisai": true,
	"Matahari & Bulan": true,
}

// Summary reports row counts from a completed ingestion run.
type Summary struct {
	Series   int
	Sets     int
	Rarities int
	Cards    int
	// ImagesHosted counts images copied into the object store by this run.
	ImagesHosted int
	Failures     []IngestFailure
}

// IngestFailure records one item (a card, or a listing/results page) that
// failed after client.get exhausted its own retries. Run collects these
// instead of aborting so one bad card doesn't cost hours of otherwise-good
// progress; the recorded ExpansionCode/CardID is enough to target a later,
// independent retry of just this item instead of rerunning the whole set.
type IngestFailure struct {
	ExpansionCode string
	CardID        string // empty for a listing/results-page failure
	Stage         string
	Operation     string
	Err           error
}

func (f IngestFailure) Error() string {
	if f.CardID != "" {
		return fmt.Sprintf("set %s: %s (card %s): %v", f.ExpansionCode, f.Stage, f.CardID, f.Err)
	}
	return fmt.Sprintf("set %s: %s: %v", f.ExpansionCode, f.Stage, f.Err)
}

// Ingester ingests Pokémon Asia catalog data into the games/series/
// expansion_sets/rarities/cards tables. It constructs its own
// crud.Repository instances directly from a *gorm.DB rather than going
// through provider/repository_provider.go, since nothing else needs these
// repositories yet (mirrors ticket 03's tcgdex ingester).
type Ingester struct {
	games       crud.Repository[entity.Game]
	locales     crud.Repository[entity.Locale]
	series      crud.Repository[entity.Series]
	sets        crud.Repository[entity.ExpansionSet]
	rarities    crud.Repository[entity.Rarity]
	cards       repository.CardRepository
	identity    service.CardIngestionService
	discovering bool
	transactor  crud.Transactor
	client      *client
	admission   repository.CatalogRunRepository

	// store receives hosted images (ADR-0016). Nil means image hosting is off.
	store        objectstore.ObjectStore
	imagesHosted atomic.Int64

	// gameID is set once at the start of Run and read (never written)
	// concurrently afterward, so no locking is needed for it.
	gameID uuid.UUID

	// rarityMu guards rarityCache: a (GameID, code)->ID cache for
	// resolveRarityID, looked up concurrently by every card in a set's
	// errgroup. Keyed on GameID too, not just code, to match Rarity's own
	// natural key (game_id, code) — even though gameID is fixed for this
	// Ingester's whole lifetime today, a bare code key would silently
	// collide across games if that ever changed.
	rarityMu    sync.Mutex
	rarityCache map[rarityCacheKey]uuid.UUID

	// failuresMu guards failures, appended to concurrently from ingestSet's
	// errgroup (one goroutine per card) as well as from Run's own sequential
	// loop.
	failuresMu sync.Mutex
	failures   []IngestFailure
}

// recordFailure logs and stores a non-fatal, retries-exhausted failure so
// Run can report it in Summary.Failures instead of aborting the whole
// ingestion over it.
func (in *Ingester) recordFailure(f IngestFailure) {
	logger.Warn(f.Error())
	in.failuresMu.Lock()
	in.failures = append(in.failures, f)
	in.failuresMu.Unlock()
	operation := f.Operation
	if operation == "" {
		operation = "process-source-record"
	}
	service.ReportCardDiscovery(in.identity, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, Operation: operation, RecordID: f.CardID, Failed: true, Cause: f.Err})
}

type rarityCacheKey struct {
	gameID uuid.UUID
	code   string
}

// NewIngester builds an Ingester backed by the given *gorm.DB. A nil store
// turns image hosting off: the run logs a warning and rows keep an empty
// image key.
func NewIngester(db *gorm.DB, store objectstore.ObjectStore, requestInterval time.Duration) *Ingester {
	return &Ingester{
		identity:   service.NewCardIngestionService(crud.NewTransactor(db), crud.NewRepository[entity.ExpansionSet](db), repository.NewCardRepository(crud.NewRepository[entity.Card](db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db)), newClient(requestInterval), crud.NewRepository[entity.CardEmbedding](db), store, mapper.ImageHost{}),
		store:      store,
		transactor: crud.NewTransactor(db),
		games:      crud.NewRepository[entity.Game](db),
		locales:    crud.NewRepository[entity.Locale](db),
		series:     crud.NewRepository[entity.Series](db),
		sets:       crud.NewRepository[entity.ExpansionSet](db),
		rarities:   crud.NewRepository[entity.Rarity](db),
		cards:      repository.NewCardRepository(crud.NewRepository[entity.Card](db)),
		client:     newClient(requestInterval),
		admission:  repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](db)),
	}
}

// Run ingests every Expansion Set under every target Series, upserting
// Game/Series/ExpansionSet/Rarity/Card rows. Both filters are debug aids —
// the ticket scope is fixed to all four Series and every Expansion Set
// under them:
//   - if seriesFilter is non-empty, only that one Series is ingested.
//   - if setFilter is non-empty, only the Expansion Set with that site code
//     is ingested, independent of seriesFilter (its own Series is resolved
//     from the listing that carries it, same as any other run).
//
// Re-running with the same arguments is idempotent: existing rows are
// updated in place rather than duplicated.
func (in *Ingester) Run(ctx context.Context, seriesFilter, setFilter string) (Summary, error) {
	var summary Summary
	err := in.admission.WithManualHosting(ctx, func(ctx context.Context) error {
		var err error
		summary, err = in.run(ctx, seriesFilter, setFilter, true)
		return err
	})
	return summary, err
}

// Discover uses normal source eligibility without creating Cards. Like Run, it is serial per Ingester.
func (in *Ingester) Discover(ctx context.Context, writer service.CardIngestionService) error {
	previous := in.identity
	in.identity, in.discovering = writer, true
	defer func() { in.identity, in.discovering = previous, false }()
	summary, err := in.Run(ctx, "", "")
	if err != nil {
		return err
	}
	var failures error
	for _, failure := range summary.Failures {
		failures = errors.Join(failures, failure.Err)
	}
	if failures != nil {
		return failures
	}
	return ctx.Err()
}

// SyncExpansionSets is Run with card crawling disabled, so it can backfill
// listing-derived Expansion Set fields without re-crawling every card.
func (in *Ingester) SyncExpansionSets(ctx context.Context, seriesFilter, setFilter string) (Summary, error) {
	var summary Summary
	err := in.admission.WithManualHosting(ctx, func(ctx context.Context) error {
		var err error
		summary, err = in.run(ctx, seriesFilter, setFilter, false)
		return err
	})
	return summary, err
}

func (in *Ingester) run(ctx context.Context, seriesFilter, setFilter string, crawlCards bool) (Summary, error) {
	in.failuresMu.Lock()
	in.failures = nil
	in.failuresMu.Unlock()
	logger.Infof("starting ingestion (series filter: %q, set filter: %q, crawl cards: %t)", seriesFilter, setFilter, crawlCards)
	if in.store == nil {
		logger.Warn("R2 is not configured (set R2_ACCOUNT_ID, R2_ACCESS_KEY_ID, R2_SECRET_ACCESS_KEY, R2_BUCKET): skipping image hosting, catalog images will be empty")
	}

	game, err := in.upsertGame(ctx)
	if err != nil {
		return Summary{}, fmt.Errorf("upserting game: %w", err)
	}
	in.gameID = game.ID

	locale, err := in.upsertLocale(ctx, localeCode)
	if err != nil {
		return Summary{}, fmt.Errorf("upserting locale: %w", err)
	}

	listings, err := in.enumerateExpansions(ctx, seriesFilter, setFilter)
	if err != nil {
		return Summary{}, &apperr.CatalogPartialError{Err: fmt.Errorf("enumerating expansions: %w", err)}
	}
	logger.Infof("enumerated %d expansion set(s) to ingest", len(listings))

	var summary Summary
	seriesCache := map[string]entity.Series{}
	for i, listing := range listings {
		if ctx.Err() != nil {
			return summary, ctx.Err()
		}

		seriesRow, ok := seriesCache[listing.Series]
		if !ok {
			seriesRow, err = in.upsertSeries(ctx, game.ID, listing.Series)
			if err != nil {
				in.recordFailure(IngestFailure{Operation: "save-series", ExpansionCode: listing.Code, Stage: "upserting series " + listing.Series, Err: err})
				continue
			}
			seriesCache[listing.Series] = seriesRow
			summary.Series++
		}

		set, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, seriesRow.ID, listing)
		if err != nil {
			in.recordFailure(IngestFailure{Operation: "save-expansion-set", ExpansionCode: listing.Code, Stage: "upserting expansion set", Err: err})
			continue
		}
		summary.Sets++
		in.hostSetCover(ctx, set, listing.Code)

		if !crawlCards {
			logger.Infof("[%d/%d] synced set %s (%s, series %s)", i+1, len(listings), listing.Code, listing.Name, listing.Series)
			continue
		}

		logger.Infof("[%d/%d] ingesting set %s (%s, series %s)...", i+1, len(listings), listing.Code, listing.Name, listing.Series)
		n, err := in.ingestSet(ctx, set.ID, listing.Code)
		if err != nil {
			if !apperr.IsCatalogPartial(err) {
				return summary, err
			}
			in.recordFailure(IngestFailure{ExpansionCode: listing.Code, Stage: "ingesting set", Err: err})
			continue
		}
		summary.Cards += n
		logger.Infof("[%d/%d] finished set %s: %d card(s) ingested", i+1, len(listings), listing.Code, n)
	}

	in.rarityMu.Lock()
	summary.Rarities = len(in.rarityCache)
	in.rarityMu.Unlock()
	summary.ImagesHosted = int(in.imagesHosted.Load())

	in.failuresMu.Lock()
	summary.Failures = append([]IngestFailure(nil), in.failures...)
	in.failuresMu.Unlock()

	logger.Infof(
		"ingestion finished: %d series, %d sets, %d rarities, %d cards, %d image(s) hosted, %d failure(s)",
		summary.Series, summary.Sets, summary.Rarities, summary.Cards, summary.ImagesHosted, len(summary.Failures),
	)

	return summary, nil
}

// enumerateExpansions paginates GET /card-search/?pageNo=N until a page
// returns no listings, keeping only listings under a target Series
// (optionally narrowed further to a single seriesFilter and/or a single
// setFilter — see Run's doc comment).
func (in *Ingester) enumerateExpansions(ctx context.Context, seriesFilter, setFilter string) ([]expansionListing, error) {
	var out []expansionListing
	catalogprogress.Record(ctx, "List Pokémon Asia Expansion Sets", 0, nil, "Expansion Sets")
	for pageNo := 1; ; pageNo++ {
		doc, _, err := in.client.expansionListPage(ctx, pageNo)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// Retries are already exhausted at this point (client.get's own
			// job) - a page we can't reach means we can't discover what's
			// beyond it, so stop paginating but keep whatever was already
			// found rather than losing it.
			in.recordFailure(IngestFailure{Operation: "list-expansion-sets", Stage: fmt.Sprintf("fetching expansion list page %d", pageNo), Err: err})
			break
		}

		page := parseExpansionListings(doc)
		if len(page) == 0 {
			break
		}

		for _, listing := range page {
			if !targetSeries[listing.Series] {
				continue
			}
			if seriesFilter != "" && listing.Series != seriesFilter {
				continue
			}
			if setFilter != "" && listing.Code != setFilter {
				continue
			}
			out = append(out, listing)
		}
		catalogprogress.Record(ctx, "List Pokémon Asia Expansion Sets", int64(len(out)), nil, "Expansion Sets")
	}
	service.ReportCardDiscovery(in.identity, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, Operation: "list-expansion-sets", Count: len(out)})
	return out, nil
}

// ingestSet enumerates every card id under one Expansion Set with a single
// regulation=all pass, resolves each card's rarity code via a sweep of the
// results-list rarity filter, then fetches and upserts each card's detail
// with bounded concurrency. It returns the number of cards ingested.
//
// A page or card that fails after client.get exhausts its own retries is
// recorded via in.recordFailure and skipped rather than aborting the set;
// ingestSet only returns a non-nil error when ctx itself has been canceled
// by the caller (e.g. Ctrl+C), since retrying or recording more failures at
// that point would be pointless.
func (in *Ingester) ingestSet(ctx context.Context, expansionSetID uuid.UUID, expansionCode string) (int, error) {
	ids, rarityOptions, err := in.enumerateSetCardIDs(ctx, expansionCode)
	if err != nil {
		return 0, &apperr.CatalogPartialError{Err: err}
	}
	records, err := in.identity.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: expansionSetID, Routine: true})
	if err != nil {
		return 0, err
	}
	known := map[string]dto.CardSourceRecord{}
	listed := map[string]bool{}
	for _, id := range ids {
		listed[id] = true
	}
	for _, record := range records {
		if record.Source != entity.SourcePokemonAsia || record.ExpansionSetID != expansionSetID {
			continue
		}
		known[record.UpstreamID] = record
		if !listed[record.UpstreamID] && record.Work == "unfinished" {
			ids = append(ids, record.UpstreamID)
		}
	}
	logger.Infof("set %s: %d source record(s) to select", expansionCode, len(ids))

	var rarityByCard map[string]string
	var sweepIncomplete bool
	for _, id := range ids {
		if record, ok := known[id]; ok && record.Work != "unfinished" {
			continue
		}
		rarityByCard, sweepIncomplete, err = in.sweepRarities(ctx, expansionCode, rarityOptions)
		if err != nil {
			return 0, err
		}
		break
	}

	var cardCount atomic.Int64
	pending := make([]dto.IngestCardRequest, len(ids))
	var processed atomic.Int64
	var progressMu sync.Mutex
	catalogprogress.Record(ctx, "Read Pokémon Asia source details", 0, new(int64(len(ids))), "source records")
	group, groupCtx := errgroup.WithContext(ctx)
	group.SetLimit(maxConcurrency)
	for index, id := range ids {
		group.Go(func() error {
			defer func() {
				progressMu.Lock()
				defer progressMu.Unlock()
				done := processed.Add(1)
				catalogprogress.Record(ctx, "Read Pokémon Asia source details", done, new(int64(len(ids))), "source records")
				if done%20 == 0 || int(done) == len(ids) {
					logger.Infof("set %s: processed %d/%d card(s)", expansionCode, done, len(ids))
				}
			}()

			if record, ok := known[id]; ok && record.Work != "unfinished" {
				outcome := "skipped"
				if record.Work == "review" {
					outcome = "review"
				}
				service.ReportCardDiscovery(in.identity, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, RecordID: id, Outcome: outcome})
				logger.Infof("set %s: source %s: %s", expansionCode, id, record.Work)
				if record.Work == "hosting-only" && record.CardID != nil && !in.discovering {
					in.hostCardImage(groupCtx, entity.Card{BaseEntity: crud.BaseEntity{ID: *record.CardID}}, expansionCode, id, entity.SourcePokemonAsia)
				}
				return nil
			}
			rarityCode, ok := rarityByCard[id]
			if !ok && !listed[id] {
				// A saved unfinished record remains retryable when a listing omits it.
				ok = true
			}
			if !ok {
				// A card enumerated via regulation=all but not returned by
				// any known rarity[] filter id - log and skip it rather
				// than blocking the rest of the set (see the ticket's
				// "card whose rarity can't be resolved" criterion).
				//
				// sweepIncomplete means at least one rarity page fetch
				// already exhausted its retries and was recorded as its own
				// failure above - this card may simply be one this ingester
				// never got to see, not one genuinely absent from every
				// bucket. Say so, since the fix for that is re-running the
				// whole set, not retrying this one card.
				reason := "card not found under any known rarity filter id"
				if sweepIncomplete {
					reason = "rarity unresolved: this set's rarity sweep hit an earlier page-fetch failure (see other failures for this set) - re-run the whole set rather than retrying this card alone"
				}
				in.recordFailure(IngestFailure{
					ExpansionCode: expansionCode,
					CardID:        id,
					Stage:         "resolving rarity",
					Operation:     "resolve-rarity",
					Err:           &apperr.CatalogPartialError{Err: fmt.Errorf("%s", reason)},
				})
				return nil
			}

			rarityID := known[id].RarityID
			if rarityCode != "" {
				var resolveErr error
				rarityID, resolveErr = in.resolveRarityID(groupCtx, rarityCode)
				if resolveErr != nil {
					if groupCtx.Err() != nil {
						return fmt.Errorf("ingesting card %s: %w", id, resolveErr)
					}
					in.recordFailure(IngestFailure{Operation: "resolve-rarity", ExpansionCode: expansionCode, CardID: id, Stage: "ingesting card", Err: fmt.Errorf("resolving rarity %s: %w", rarityCode, resolveErr)})
					return nil
				}
			}
			if err := in.identity.TrackSource(groupCtx, dto.CardSourceDiscovery{ExpansionSetID: expansionSetID, Source: entity.SourcePokemonAsia, UpstreamID: id, ReferenceURL: baseURL + "/card-search/detail/" + id + "/", RarityID: rarityID}); err != nil {
				return err
			}
			item, err := in.prepareCard(groupCtx, expansionSetID, id, rarityID)
			if err != nil {
				if groupCtx.Err() != nil {
					return fmt.Errorf("ingesting card %s: %w", id, err)
				}
				in.recordFailure(IngestFailure{Operation: "fetch-source-detail", ExpansionCode: expansionCode, CardID: id, Stage: "ingesting card", Err: err})
				return nil
			}
			service.ReportCardDiscovery(in.identity, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, RecordID: id, Operation: "fetch-source-detail"})
			pending[index] = item
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return 0, err
	}

	// Fetch the whole set before accepting new identities; arrival order cannot prove a reused number.
	numberCounts := map[string]int{}
	for _, record := range known {
		if record.Work != "unfinished" {
			numberCounts[catalogidentity.CardNumberKey(record.Number)]++
		}
	}
	for _, item := range pending {
		if item.Observation.UpstreamID != "" {
			numberCounts[catalogidentity.CardNumberKey(item.Card.LocalID)]++
		}
	}
	group, groupCtx = errgroup.WithContext(ctx)
	group.SetLimit(maxConcurrency)
	for _, item := range pending {
		if item.Observation.UpstreamID == "" {
			continue
		}
		item.Observation.ReusedNumber = numberCounts[catalogidentity.CardNumberKey(item.Card.LocalID)] > 1
		group.Go(func() error {
			if err := in.ingestCard(groupCtx, expansionCode, item); err != nil {
				if groupCtx.Err() != nil {
					return err
				}
				in.recordFailure(IngestFailure{ExpansionCode: expansionCode, CardID: item.Observation.UpstreamID, Stage: "ingesting card", Err: err})
				return nil
			}
			cardCount.Add(1)
			return nil
		})
	}
	if err := group.Wait(); err != nil {
		return 0, err
	}
	logger.Infof("set %s: saved %d source record(s)", expansionCode, cardCount.Load())
	return int(cardCount.Load()), nil
}

// enumerateSetCardIDs paginates GET /card-search/list/?...&regulation=all
// for one Expansion Set until a page returns no card ids, returning every
// id found. It also returns the rarity[] filter's id->code options, parsed
// from the first page fetched (the filter widget is present on every
// results-list response regardless of how many cards match - see
// mapper.go's parseRarityFilterOptions).
func (in *Ingester) enumerateSetCardIDs(ctx context.Context, expansionCode string) ([]string, map[string]string, error) {
	var ids []string
	var rarityOptions map[string]string
	catalogprogress.Record(ctx, "List Pokémon Asia source records", 0, nil, "source records")
	for pageNo := 1; ; pageNo++ {
		doc, _, err := in.client.resultsPage(ctx, expansionCode, pageNo)
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, ctx.Err()
			}
			in.recordFailure(IngestFailure{
				ExpansionCode: expansionCode,
				Operation:     "list-source-records",
				Stage:         fmt.Sprintf("fetching results page %d", pageNo),
				Err:           err,
			})
			break
		}

		if pageNo == 1 {
			rarityOptions = parseRarityFilterOptions(doc)
		}

		page := parseResultCardIDs(doc)
		if len(page) == 0 {
			break
		}
		ids = append(ids, page...)
		catalogprogress.Record(ctx, "List Pokémon Asia source records", int64(len(ids)), nil, "source records")
	}
	service.ReportCardDiscovery(in.identity, dto.CardDiscoveryEvent{Source: entity.SourcePokemonAsia, Operation: "list-source-records", Count: len(ids)})
	return ids, rarityOptions, nil
}

// sweepRarities resolves every enumerated card's rarity code for one
// Expansion Set. It queries the results-list endpoint once per known
// rarity[] filter id (most return zero cards for a given set) and
// paginates each, attributing that id's code to every card id it returns.
// See ADR-0010: this replaces the mis-scraped detail-page field as the
// authoritative source of Card Rarity.
//
// The returned bool is true if any rarity page fetch exhausted its retries
// (already recorded via in.recordFailure) - the caller uses this to tell a
// card genuinely absent from every rarity bucket apart from one this sweep
// simply never reached, which need different, differently-actionable
// failure messages (see ingestSet).
func (in *Ingester) sweepRarities(ctx context.Context, expansionCode string, rarityOptions map[string]string) (map[string]string, bool, error) {
	byCard := map[string]string{}
	incomplete := false
	var pages int64
	catalogprogress.Record(ctx, "Read Pokémon Asia rarity listings", 0, nil, "listing pages")
	for rarityFilterID, code := range rarityOptions {
		for pageNo := 1; ; pageNo++ {
			doc, _, err := in.client.rarityResultsPage(ctx, expansionCode, rarityFilterID, pageNo)
			if err != nil {
				if ctx.Err() != nil {
					return nil, false, ctx.Err()
				}
				in.recordFailure(IngestFailure{
					ExpansionCode: expansionCode,
					Operation:     "list-rarity-records",
					Stage:         fmt.Sprintf("fetching rarity %s results page %d", code, pageNo),
					Err:           &apperr.CatalogPartialError{Err: err},
				})
				incomplete = true
				break
			}

			pages++
			catalogprogress.Record(ctx, "Read Pokémon Asia rarity listings", pages, nil, "listing pages")
			page := parseResultCardIDs(doc)
			if len(page) == 0 {
				break
			}
			for _, id := range page {
				byCard[id] = code
			}
		}
	}
	return byCard, incomplete, nil
}

// prepareCard parses source details using the rarity saved from listing discovery.
func (in *Ingester) prepareCard(ctx context.Context, setID uuid.UUID, id string, rarityID uuid.UUID) (dto.IngestCardRequest, error) {
	doc, raw, err := in.client.cardDetail(ctx, id)
	if err != nil {
		return dto.IngestCardRequest{}, &apperr.CatalogPartialError{Err: fmt.Errorf("fetching card detail: %w", err)}
	}
	detail := parseCardDetail(doc)
	if detail.LocalID == "" {
		return dto.IngestCardRequest{}, &apperr.CatalogPartialError{Err: fmt.Errorf("card %s: missing local id", id)}
	}
	imageURL := detail.ImageURL
	if imageURL == "" {
		imageURL = cardImageURL(id)
	}
	return dto.IngestCardRequest{Card: mapCard(detail, setID, rarityID, imageURL, raw), Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: id, Number: detail.DisplayedNumber, ReferenceURL: baseURL + "/card-search/detail/" + id + "/"}}, nil
}

func (in *Ingester) ingestCard(ctx context.Context, expansionCode string, item dto.IngestCardRequest) error {
	saved, err := in.upsertCard(ctx, item.Card, item.Observation)
	if err != nil {
		return err
	}
	if !saved.IsZero() {
		in.hostCardImage(ctx, saved, expansionCode, item.Observation.UpstreamID, entity.SourcePokemonAsia)
	}
	return nil
}

func (in *Ingester) upsertGame(ctx context.Context) (entity.Game, error) {
	game, err := in.games.FindFirst(ctx, crud.Specification[entity.Game]{
		Model: entity.Game{Slug: gameSlug},
	})
	if err != nil {
		return entity.Game{}, err
	}
	if !game.IsZero() {
		return game, nil
	}
	return in.games.Insert(ctx, entity.Game{Slug: gameSlug, Name: gameName})
}

// upsertLocale find-or-creates a Locale row for the given code. Called once
// serially before any concurrent work, so no caching/locking is needed.
func (in *Ingester) upsertLocale(ctx context.Context, code string) (entity.Locale, error) {
	locale, err := in.locales.FindFirst(ctx, crud.Specification[entity.Locale]{
		Model: entity.Locale{Code: code},
	})
	if err != nil {
		return entity.Locale{}, err
	}
	if !locale.IsZero() {
		return locale, nil
	}
	return in.locales.Insert(ctx, entity.Locale{Code: code})
}

func (in *Ingester) upsertSeries(ctx context.Context, gameID uuid.UUID, name string) (entity.Series, error) {
	code := slugifySeries(name)

	existing, err := in.series.FindFirst(ctx, crud.Specification[entity.Series]{
		Model: entity.Series{GameID: gameID, Code: code},
	})
	if err != nil {
		return entity.Series{}, err
	}
	if existing.IsZero() {
		return in.series.Insert(ctx, entity.Series{GameID: gameID, Code: code, Name: name})
	}
	if existing.Name != name {
		existing.Name = name
		return in.series.Update(ctx, existing)
	}
	return existing, nil
}

func (in *Ingester) upsertExpansionSet(ctx context.Context, gameID, localeID, seriesID uuid.UUID, listing expansionListing) (entity.ExpansionSet, error) {
	saved, _, err := in.saveExpansionSet(ctx, gameID, localeID, seriesID, listing)
	return saved, err
}

// ownedByAsia selects Asia cover hosting, not metadata takeover permission.
func ownedByAsia(updatedBy string) bool {
	return updatedBy == entity.SourcePokemonAsia
}

func (in *Ingester) upsertCard(ctx context.Context, card entity.Card, observation dto.CardSourceObservation) (entity.Card, error) {
	saved, _, err := in.saveCard(ctx, card, observation)
	return saved, err
}

// resolveRarityID find-or-creates a Rarity row for the given code and
// caches the result. Guarded by rarityMu since it's called concurrently by
// every card in a set's errgroup. Name defaults to the raw code: the source
// page exposes no readable rarity name (see docs/adr/0009) — a human
// curates a nicer Name later without needing a new ingestion field.
func (in *Ingester) resolveRarityID(ctx context.Context, code string) (uuid.UUID, error) {
	in.rarityMu.Lock()
	defer in.rarityMu.Unlock()

	key := rarityCacheKey{gameID: in.gameID, code: code}
	if id, ok := in.rarityCache[key]; ok {
		return id, nil
	}

	rarity, err := in.rarities.FindFirst(ctx, crud.Specification[entity.Rarity]{
		Model: entity.Rarity{GameID: in.gameID, Code: code},
	})
	if err != nil {
		return uuid.UUID{}, err
	}
	if rarity.IsZero() {
		rarity, err = in.rarities.Insert(ctx, entity.Rarity{GameID: in.gameID, Code: code, Name: code})
		if err != nil {
			return uuid.UUID{}, err
		}
	}

	if in.rarityCache == nil {
		in.rarityCache = map[rarityCacheKey]uuid.UUID{}
	}
	in.rarityCache[key] = rarity.ID
	return rarity.ID, nil
}

// staleRegulationMarkCodes is the set of single-letter Regulation Mark
// codes (see GLOSSARY.md) the pre-fix ingester mistakenly wrote into
// rarities.code instead of a real Kelangkaan rarity code (ticket 11 /
// ADR-0010). "A" and "C" are deliberately excluded even though the same bug
// produced them too: both are also genuine, currently-valid Kelangkaan
// rarity codes, so a row under either code can legitimately be in active,
// correct use - the zero-referencing-Cards guard in cleanupRaritiesByCode
// already prevents deleting one that's referenced today, but a code that
// can never be a real rarity has no such ambiguity at all, which is the bar
// for belonging on this list. A leftover, currently-unreferenced "A"/"C"
// row is harmless (find-or-create simply recreates it under the same code
// if a future card needs it) and is left for a human to clear by hand.
var staleRegulationMarkCodes = []string{"B", "D", "E", "F", "G", "H", "I", "J"}

// CleanupResult reports what CleanupStaleRarities did (or found) for one
// candidate code.
type CleanupResult struct {
	Code    string
	Deleted bool
	// CardCount is >0 when the row was left in place because Cards still
	// reference it (Deleted is always false in that case).
	CardCount int
}

// CleanupStaleRarities is a one-time, opt-in fix for ticket 11: earlier runs
// of this ingester (before the rarity/Regulation-Mark bug fix) populated
// `rarities` rows with Regulation Mark letters instead of real print-rarity
// codes. It deletes only rows whose code is in staleRegulationMarkCodes AND
// have zero referencing Cards. A matching row that's still referenced is
// reported, not deleted - that means a corrected re-ingestion of whatever
// set(s) reference it hasn't fully run yet, and deleting it now would
// dangle those Cards' rarity_id.
func (in *Ingester) CleanupStaleRarities(ctx context.Context) ([]CleanupResult, error) {
	var results []CleanupResult
	err := in.admission.WithManualHosting(ctx, func(ctx context.Context) error {
		var err error
		results, err = in.cleanupRaritiesByCode(ctx, staleRegulationMarkCodes)
		return err
	})
	return results, err
}

// cleanupRaritiesByCode implements CleanupStaleRarities against an
// arbitrary candidate code list. Split out so tests can exercise the
// delete-vs-report logic against codes they control, independent of
// whatever real rarity data already exists under staleRegulationMarkCodes
// in this package's shared, non-truncated test DB (see testdb_test.go).
func (in *Ingester) cleanupRaritiesByCode(ctx context.Context, codes []string) ([]CleanupResult, error) {
	game, err := in.upsertGame(ctx)
	if err != nil {
		return nil, fmt.Errorf("upserting game: %w", err)
	}

	var results []CleanupResult
	for _, code := range codes {
		rarity, err := in.rarities.FindFirst(ctx, crud.Specification[entity.Rarity]{
			Model: entity.Rarity{GameID: game.ID, Code: code},
		})
		if err != nil {
			return results, fmt.Errorf("looking up rarity %s: %w", code, err)
		}
		if rarity.IsZero() {
			continue
		}

		referencingCards, err := in.cards.FindAll(ctx, crud.Specification[entity.Card]{
			Model: entity.Card{RarityID: rarity.ID},
		})
		if err != nil {
			return results, fmt.Errorf("checking references to rarity %s: %w", code, err)
		}
		if len(referencingCards) > 0 {
			logger.Warnf("rarity %q (id %s) still referenced by %d card(s) - not deleted", code, rarity.ID, len(referencingCards))
			results = append(results, CleanupResult{Code: code, CardCount: len(referencingCards)})
			continue
		}

		if err := in.rarities.Delete(ctx, rarity); err != nil {
			return results, fmt.Errorf("deleting stale rarity %s: %w", code, err)
		}
		logger.Infof("deleted stale rarity %q (id %s)", code, rarity.ID)
		results = append(results, CleanupResult{Code: code, Deleted: true})
	}

	return results, nil
}
