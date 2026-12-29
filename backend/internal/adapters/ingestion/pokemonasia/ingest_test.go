package pokemonasia

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/core/catalogprogress"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"golang.org/x/time/rate"
)

func testIngester(t *testing.T) *Ingester {
	t.Helper()
	in := NewIngester(testDB(t), nil, 0)
	in.client.limiter = rate.NewLimiter(rate.Inf, 0)
	return in
}

func TestIngester_UpsertGame_Idempotent(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	first, err := in.upsertGame(ctx)
	require.NoError(t, err)
	assert.Equal(t, gameSlug, first.Slug)

	second, err := in.upsertGame(ctx)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID, "second call must find the existing row, not create a duplicate")

	rows, err := in.games.FindAll(ctx, crud.Specification[entity.Game]{Model: entity.Game{Slug: gameSlug}})
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

func TestIngester_UpsertSeries_IdempotentAndUpdates(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)

	name := "Test Series " + uniqueCode(t)

	first, err := in.upsertSeries(ctx, game.ID, name)
	require.NoError(t, err)
	assert.Equal(t, name, first.Name)
	assert.Equal(t, slugifySeries(name), first.Code)

	second, err := in.upsertSeries(ctx, game.ID, name)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID, "second call must find the existing row, not create a duplicate")

	rows, err := in.series.FindAll(ctx, crud.Specification[entity.Series]{
		Model: entity.Series{GameID: game.ID, Code: slugifySeries(name)},
	})
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

func TestIngester_UpsertSeries_LeavesImageKeyAlone(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)

	name := "Test Series " + uniqueCode(t)
	row, err := in.upsertSeries(ctx, game.ID, name)
	require.NoError(t, err)

	// A later host-series-images run sets the key; a rename (the only update
	// upsertSeries makes) must not clobber it.
	row.ImageKey = "series/x.0123abcd.webp"
	_, err = in.series.Update(ctx, row)
	require.NoError(t, err)

	renamed, err := in.upsertSeries(ctx, game.ID, name+" ")
	require.NoError(t, err)
	assert.Equal(t, row.ImageKey, renamed.ImageKey)

	again, err := in.upsertSeries(ctx, game.ID, name+" ")
	require.NoError(t, err)
	assert.Equal(t, row.ImageKey, again.ImageKey)
}

func TestIngester_Series_UniqueConstraint(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	code := uniqueCode(t)

	_, err = in.series.Insert(ctx, entity.Series{GameID: game.ID, Code: code, Name: "A"})
	require.NoError(t, err)

	_, err = in.series.Insert(ctx, entity.Series{GameID: game.ID, Code: code, Name: "B"})
	assert.Error(t, err, "duplicate (game_id, code) must be rejected by the unique index")
}

func TestIngester_UpsertExpansionSet_IdempotentAndPopulatesReleaseDate(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	locale, err := in.upsertLocale(ctx, "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(ctx, game.ID, "Test Series "+uniqueCode(t))
	require.NoError(t, err)

	code := uniqueCode(t)
	listing := expansionListing{Series: series.Name, Code: code, Name: "Original Name", ReleaseDate: mustParseDate(t, "01-02-2026"), ImageURL: "https://example.test/a.png"}

	first, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, series.ID, listing)
	require.NoError(t, err)
	assert.Equal(t, "Original Name", first.Name)
	assert.Equal(t, "https://example.test/a.png", first.SourceImageURL)
	require.NotNil(t, first.ReleaseDate)
	assert.True(t, first.ReleaseDate.Equal(listing.ReleaseDate))
	require.NotNil(t, first.SeriesID)
	assert.Equal(t, series.ID, *first.SeriesID)

	listing.Name = "Updated Name"
	listing.ImageURL = "https://example.test/b.png"
	second, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, series.ID, listing)
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID, "must update the existing row, not create a duplicate")
	assert.Equal(t, "Original Name", second.Name)
	assert.Equal(t, "https://example.test/b.png", second.SourceImageURL)

	rows, err := in.sets.FindAll(ctx, crud.Specification[entity.ExpansionSet]{
		Model: entity.ExpansionSet{GameID: game.ID, Code: code},
	})
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

func TestIngester_UpsertExpansionSet_KeepsAdminMetadata(t *testing.T) {
	for _, source := range []string{entity.SourceAdmin} {
		t.Run(source, func(t *testing.T) {
			in := testIngester(t)
			ctx := context.Background()

			game, err := in.upsertGame(ctx)
			require.NoError(t, err)
			locale, err := in.upsertLocale(ctx, "id")
			require.NoError(t, err)
			handSeries, err := in.upsertSeries(ctx, game.ID, "Hand Series "+uniqueCode(t))
			require.NoError(t, err)
			siteSeries, err := in.upsertSeries(ctx, game.ID, "Site Series "+uniqueCode(t))
			require.NoError(t, err)

			code := uniqueCode(t)
			handDate := mustParseDate(t, "01-02-2026")
			owned, err := in.sets.Insert(ctx, entity.ExpansionSet{
				GameID: game.ID, Code: code, Name: "Hand Name", LocaleID: locale.ID,
				SeriesID: &handSeries.ID, ReleaseDate: &handDate, CreatedBy: source, UpdatedBy: source,
			})
			require.NoError(t, err)

			got, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, siteSeries.ID, expansionListing{
				Series: siteSeries.Name, Code: code, Name: "Site Name", ReleaseDate: mustParseDate(t, "05-06-2026"), ImageURL: "https://example.test/site.png",
			})
			require.NoError(t, err)

			assert.Equal(t, owned.ID, got.ID)
			stored, err := in.sets.FindFirst(ctx, crud.Specification[entity.ExpansionSet]{Model: entity.ExpansionSet{GameID: game.ID, Code: code}})
			require.NoError(t, err)
			assert.Equal(t, "Hand Name", stored.Name)
			assert.Equal(t, handSeries.ID, *stored.SeriesID)
			assert.True(t, stored.ReleaseDate.Equal(handDate))
			assert.Equal(t, "https://example.test/site.png", stored.SourceImageURL)
			assert.Equal(t, source, stored.UpdatedBy, "ingestion never changes the updater")
		})
	}
}

func TestIngester_UpsertCard_KeepsAdminAndAsiaMetadata(t *testing.T) {
	for _, source := range []string{entity.SourceAdmin} {
		t.Run(source, func(t *testing.T) {
			in := testIngester(t)
			ctx := context.Background()

			game, err := in.upsertGame(ctx)
			require.NoError(t, err)
			in.gameID = game.ID
			locale, err := in.upsertLocale(ctx, "id")
			require.NoError(t, err)
			series, err := in.upsertSeries(ctx, game.ID, "Test Series "+uniqueCode(t))
			require.NoError(t, err)
			set, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, series.ID, expansionListing{
				Code: uniqueCode(t), Name: "Set", ReleaseDate: mustParseDate(t, "01-01-2026"),
			})
			require.NoError(t, err)
			rarityID, err := in.resolveRarityID(ctx, "C")
			require.NoError(t, err)
			otherRarityID, err := in.resolveRarityID(ctx, "U")
			require.NoError(t, err)

			hand := mapCard(cardDetail{LocalID: "001", Name: "Hand", Category: categoryTrainer}, set.ID, rarityID, "", nil)
			hand.CreatedBy, hand.UpdatedBy = entity.SourcePokemonAsia, source
			hand.ImageKey = "cards/hand"
			owned, err := in.cards.Insert(ctx, hand)
			require.NoError(t, err)
			sibling, err := in.upsertCard(ctx, mapCard(cardDetail{LocalID: "002", Name: "Sibling", Category: categoryTrainer}, set.ID, rarityID, "img", []byte("raw")), dto.CardSourceObservation{UpstreamID: "1002", Number: "002"})
			require.NoError(t, err)

			got, err := in.upsertCard(ctx, mapCard(cardDetail{LocalID: "001", Name: "Site", Category: categoryTrainer}, set.ID, otherRarityID, "site-img", []byte("site-raw")), dto.CardSourceObservation{UpstreamID: "1001", Number: "001"})
			require.NoError(t, err)
			assert.Equal(t, owned.ID, got.ID)
			siblingAgain, err := in.upsertCard(ctx, mapCard(cardDetail{LocalID: "002", Name: "Sibling v2", Category: categoryTrainer}, set.ID, rarityID, "img", []byte("raw")), dto.CardSourceObservation{UpstreamID: "1002", Number: "002"})
			require.NoError(t, err)
			assert.Equal(t, sibling.ID, siblingAgain.ID)
			assert.Equal(t, "Sibling", siblingAgain.Name)
			created, err := in.upsertCard(ctx, mapCard(cardDetail{LocalID: "003", Name: "New", Category: categoryTrainer}, set.ID, rarityID, "img3", []byte("raw")), dto.CardSourceObservation{UpstreamID: "1003", Number: "003"})
			require.NoError(t, err)
			assert.Equal(t, "New", created.Name)

			stored, err := in.cards.FindFirst(ctx, crud.Specification[entity.Card]{Model: entity.Card{ExpansionSetID: set.ID, LocalID: "001"}})
			require.NoError(t, err)
			assert.Equal(t, "Hand", stored.Name)
			assert.Equal(t, rarityID, stored.RarityID)
			assert.Equal(t, "site-img", stored.SourceImageURL)
			assert.Equal(t, "cards/hand", stored.ImageKey)
			assert.Equal(t, source, stored.UpdatedBy, "ingestion never changes the updater")
		})
	}
}

func TestIngester_ExpansionSet_UniqueConstraint(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	locale, err := in.upsertLocale(ctx, "id")
	require.NoError(t, err)
	code := uniqueCode(t)

	_, err = in.sets.Insert(ctx, entity.ExpansionSet{GameID: game.ID, Code: code, Name: "A", LocaleID: locale.ID, CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia})
	require.NoError(t, err)

	_, err = in.sets.Insert(ctx, entity.ExpansionSet{GameID: game.ID, Code: code, Name: "B", LocaleID: locale.ID, CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia})
	assert.Error(t, err, "duplicate (game_id, code) must be rejected by the unique index")
}

// TestIngester_ResolveRarityID_FindOrCreatesMidRun confirms a new rarity
// code is find-or-created the first time it's seen, not pre-seeded (see the
// plan's "Rarity is a first-class, per-Game lookup table" decision).
func TestIngester_ResolveRarityID_FindOrCreatesMidRun(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	in.gameID = game.ID

	code := "Z" + uniqueCode(t)[:8]

	existing, err := in.rarities.FindFirst(ctx, crud.Specification[entity.Rarity]{
		Model: entity.Rarity{GameID: game.ID, Code: code},
	})
	require.NoError(t, err)
	require.True(t, existing.IsZero(), "rarity must not be seeded before first use")

	first, err := in.resolveRarityID(ctx, code)
	require.NoError(t, err)

	second, err := in.resolveRarityID(ctx, code)
	require.NoError(t, err)
	assert.Equal(t, first, second, "second call must return the cached/existing row's ID, not create a duplicate")

	rows, err := in.rarities.FindAll(ctx, crud.Specification[entity.Rarity]{
		Model: entity.Rarity{GameID: game.ID, Code: code},
	})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	assert.Equal(t, code, rows[0].Name, "Name defaults to the raw code when the source exposes no readable name")
}

func TestIngester_Rarity_UniqueConstraint(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	code := uniqueCode(t)

	_, err = in.rarities.Insert(ctx, entity.Rarity{GameID: game.ID, Code: code, Name: code})
	require.NoError(t, err)

	_, err = in.rarities.Insert(ctx, entity.Rarity{GameID: game.ID, Code: code, Name: code})
	assert.Error(t, err, "duplicate (game_id, code) must be rejected by the unique index")
}

func TestIngester_UpsertCard_KeepsAsiaMetadata(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	in.gameID = game.ID
	locale, err := in.upsertLocale(ctx, "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(ctx, game.ID, "Test Series "+uniqueCode(t))
	require.NoError(t, err)
	set, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, series.ID, expansionListing{
		Code: uniqueCode(t), Name: "Set", ReleaseDate: mustParseDate(t, "01-01-2026"),
	})
	require.NoError(t, err)

	rarityID, err := in.resolveRarityID(ctx, "C")
	require.NoError(t, err)

	localID := "001"
	card := mapCard(cardDetail{LocalID: localID, Name: "First", Category: categoryTrainer}, set.ID, rarityID, "img1", []byte("raw1"))

	first, err := in.upsertCard(ctx, card, dto.CardSourceObservation{UpstreamID: "1001", Number: "001"})
	require.NoError(t, err)
	assert.Equal(t, "First", first.Name)

	updated := mapCard(cardDetail{LocalID: localID, Name: "Second", Category: categoryTrainer}, set.ID, rarityID, "img2", []byte("raw2"))
	second, err := in.upsertCard(ctx, updated, dto.CardSourceObservation{UpstreamID: "1001", Number: "001"})
	require.NoError(t, err)
	assert.Equal(t, first.ID, second.ID, "must update the existing row, not create a duplicate")
	assert.Equal(t, "First", second.Name)
	assert.Equal(t, "img2", second.SourceImageURL)

	rows, err := in.cards.FindAll(ctx, crud.Specification[entity.Card]{
		Model: entity.Card{ExpansionSetID: set.ID, LocalID: localID},
	})
	require.NoError(t, err)
	assert.Len(t, rows, 1)
}

// TestIngester_Run_EndToEnd exercises the full Run() flow (enumerate with a
// single regulation=all pass -> sweep the rarity[] filter -> per-Series/Set
// -> card detail, with bounded concurrency) against a fake server, and
// confirms a second run is idempotent (no duplicate rows).
func TestIngester_Run_EndToEnd(t *testing.T) {
	var failDetail atomic.Bool
	failDetail.Store(true)
	setCode := "MA" + uniqueCode(t)[:8]
	seriesName := "Evolusi Mega"
	cardDetailID := "16488"
	rarityFilterID := "7"
	rarityCode := "SAR"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/card-search/":
			if r.URL.Query().Get("pageNo") == "1" {
				_, _ = fmt.Fprintf(w, `<html><body><ul class="expansionList"><li class="expansion">
					<a class="expansionLink" href="/id/card-search/list/?expansionCodes=%s">
					<div class="seriesBlock"><span class="series">%s</span></div>
					<h3 class="expansionTitle">Test Set</h3>
					<time class="relaseDate" datetime="01-15-2026"></time>
					</a></li></ul></body></html>`, setCode, seriesName)
				return
			}
			w.Write([]byte(`<html><body></body></html>`)) //nolint:errcheck

		case "/card-search/list/":
			q := r.URL.Query()
			switch {
			case q.Get("regulation") == "all" && q.Get("pageNo") == "1":
				if !failDetail.Load() {
					_, _ = fmt.Fprint(w, `<html><body><ul class="list"></ul></body></html>`)
					return
				}
				// The enumeration pass's own response also carries the
				// rarity[] filter widget (real site behavior - see
				// mapper.go's parseRarityFilterOptions).
				_, _ = fmt.Fprintf(w, `<html><body>
					<div class="rarities"><div class="rarityOption">
						<input type="checkbox" name="rarity[]" value="%s"><label for="rarity_%s">%s</label>
					</div></div>
					<ul class="list"><li class="card"><a href="/id/card-search/detail/%s/"></a></li></ul>
					</body></html>`, rarityFilterID, rarityFilterID, rarityCode, cardDetailID)
				return
			case q.Get("rarity[]") == rarityFilterID && q.Get("pageNo") == "1":
				_, _ = fmt.Fprintf(w, `<html><body><ul class="list"><li class="card">
					<a href="/id/card-search/detail/%s/"></a></li></ul></body></html>`, cardDetailID)
				return
			}
			w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck

		case "/card-search/detail/" + cardDetailID + "/":
			if failDetail.Load() {
				http.NotFound(w, r)
				return
			}
			w.Write([]byte(pokemonDetailFixture)) //nolint:errcheck

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	db := testDB(t)
	// seriesName is deliberately one of the real target Series (Run's own
	// enumeration filter only keeps those) — clean up the test-created
	// ExpansionSet (and its Cards, via ON DELETE CASCADE) so repeated test
	// runs don't accumulate fake sets under the real series in this shared
	// DB (see testdb_test.go's doc comment on why it isn't truncated).
	t.Cleanup(func() {
		db.Where("code = ?", setCode).Delete(&entity.ExpansionSet{}) //nolint:errcheck
	})

	in := NewIngester(db, nil, 0)
	in.client.limiter = rate.NewLimiter(rate.Inf, 0)
	in.client.baseURL = server.URL

	var updates []catalogprogress.Update
	var progressMu sync.Mutex
	progressCtx := catalogprogress.WithReporter(t.Context(), func(update catalogprogress.Update) {
		progressMu.Lock()
		defer progressMu.Unlock()
		updates = append(updates, update)
	})
	summary, err := in.Run(progressCtx, "", "")
	progressMu.Lock()
	assert.Contains(t, updates, catalogprogress.Update{Operation: "List Pokémon Asia Expansion Sets", Processed: 1, Unit: "Expansion Sets"})
	assert.Contains(t, updates, catalogprogress.Update{Operation: "Read Pokémon Asia rarity listings", Processed: 1, Unit: "listing pages"})
	assert.Contains(t, updates, catalogprogress.Update{Operation: "List Pokémon Asia source records", Processed: 1, Unit: "source records"})
	assert.Contains(t, updates, catalogprogress.Update{Operation: "Read Pokémon Asia source details", Processed: 1, Total: new(int64(1)), Unit: "source records"})
	progressMu.Unlock()
	require.NoError(t, err)
	require.NotEmpty(t, summary.Failures)
	var failedSource entity.CardSourceRecord
	require.NoError(t, db.Where("source = ? AND upstream_id = ?", entity.SourcePokemonAsia, cardDetailID).First(&failedSource).Error)
	assert.Nil(t, failedSource.CardID)
	assert.Empty(t, failedSource.Number)
	assert.Empty(t, failedSource.ValidatedImageVersion)
	assert.Equal(t, "unfinished", failedSource.RoutineWork())
	var cardsBefore int64
	require.NoError(t, db.Model(&entity.Card{}).Where("expansion_set_id = ?", failedSource.ExpansionSetID).Count(&cardsBefore).Error)
	assert.Zero(t, cardsBefore)

	for _, operation := range []string{"save-series", "save-expansion-set", "resolve-rarity"} {
		t.Run(operation, func(t *testing.T) {
			originalSeries, originalSets, originalRarities := in.series, in.sets, in.rarities
			originalCache := in.rarityCache
			defer func() { in.rarityCache = originalCache }()
			defer func() { in.series, in.sets, in.rarities = originalSeries, originalSets, originalRarities }()
			switch operation {
			case "save-series":
				repo := mocks.NewMockRepository[entity.Series](t)
				repo.EXPECT().FindFirst(mock.Anything, mock.Anything).Return(entity.Series{}, assert.AnError)
				in.series = repo
			case "save-expansion-set":
				repo := mocks.NewMockRepository[entity.ExpansionSet](t)
				repo.EXPECT().FindAll(mock.Anything, mock.Anything).Return(nil, assert.AnError)
				in.sets = repo
			case "resolve-rarity":
				in.rarityCache = nil
				repo := mocks.NewMockRepository[entity.Rarity](t)
				repo.EXPECT().FindFirst(mock.Anything, mock.Anything).Return(entity.Rarity{}, assert.AnError)
				in.rarities = repo
			}
			failed, err := in.Run(t.Context(), "", "")
			require.NoError(t, err)
			require.NotEmpty(t, failed.Failures)
			assert.Equal(t, operation, failed.Failures[0].Operation)
		})
	}
	failDetail.Store(false)

	summary, err = in.Run(context.Background(), "", "")
	require.NoError(t, err)
	assert.Empty(t, summary.Failures)
	assert.Equal(t, 1, summary.Sets)
	assert.Equal(t, 1, summary.Cards)
	assert.Equal(t, 1, summary.Rarities)

	// Re-running must be idempotent: same row counts, not duplicated.
	summary, err = in.Run(context.Background(), "", "")
	require.NoError(t, err)
	assert.Equal(t, 1, summary.Sets)
	assert.Equal(t, 1, summary.Cards)

	game, err := in.upsertGame(context.Background())
	require.NoError(t, err)
	set, err := in.sets.FindFirst(context.Background(), crud.Specification[entity.ExpansionSet]{
		Model: entity.ExpansionSet{GameID: game.ID, Code: setCode},
	})
	require.NoError(t, err)
	require.False(t, set.IsZero())
	require.NotNil(t, set.ReleaseDate)
	require.NotNil(t, set.SeriesID)

	cards, err := in.cards.FindAll(context.Background(), crud.Specification[entity.Card]{
		Model: entity.Card{ExpansionSetID: set.ID},
	})
	require.NoError(t, err)
	require.Len(t, cards, 1)
	assert.Equal(t, "Mega Venusaur ex", cards[0].Name)
	assert.Equal(t, "001", cards[0].LocalID)
	assert.NotEqual(t, uuid.Nil, cards[0].RarityID)
	// "I" comes straight from pokemonDetailFixture's span.alpha (the
	// Regulation Mark), never from the rarity[] filter - proving rarity and
	// Regulation Mark are sourced independently (ADR-0010).
	assert.Equal(t, "I", cards[0].Attributes["regulationMark"])

	rarity, err := in.rarities.FindFirst(context.Background(), crud.Specification[entity.Rarity]{
		Model: entity.Rarity{GameID: game.ID, Code: rarityCode},
	})
	require.NoError(t, err)
	assert.Equal(t, cards[0].RarityID, rarity.ID, "rarity must resolve to the rarity[] filter's code, not the detail page")
}

// TestIngester_EnumerateExpansions_SetFilter confirms setFilter narrows
// enumeration to the one Expansion Set with that site code, independent of
// (and regardless of a mismatched) seriesFilter — see Run's doc comment on
// the -set CLI flag this backs.
func TestIngester_EnumerateExpansions_SetFilter(t *testing.T) {
	wantCode := "MA" + uniqueCode(t)[:8]
	otherCode := "SV" + uniqueCode(t)[:8]

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/card-search/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("pageNo") != "1" {
			w.Write([]byte(`<html><body></body></html>`)) //nolint:errcheck
			return
		}
		_, _ = fmt.Fprintf(w, `<html><body><ul class="expansionList">
			<li class="expansion"><a class="expansionLink" href="/id/card-search/list/?expansionCodes=%s">
				<div class="seriesBlock"><span class="series">Evolusi Mega</span></div>
				<h3 class="expansionTitle">Wanted Set</h3>
				<time class="relaseDate" datetime="01-15-2026"></time>
			</a></li>
			<li class="expansion"><a class="expansionLink" href="/id/card-search/list/?expansionCodes=%s">
				<div class="seriesBlock"><span class="series">Scarlet & Violet</span></div>
				<h3 class="expansionTitle">Other Set</h3>
				<time class="relaseDate" datetime="01-15-2026"></time>
			</a></li>
			</ul></body></html>`, wantCode, otherCode)
	}))
	t.Cleanup(server.Close)

	in := testIngester(t)
	in.client.baseURL = server.URL

	listings, err := in.enumerateExpansions(context.Background(), "", wantCode)
	require.NoError(t, err)
	require.Len(t, listings, 1)
	assert.Equal(t, wantCode, listings[0].Code)

	// A setFilter that doesn't match the given seriesFilter's Series yields
	// nothing - the two filters AND together rather than one overriding the
	// other.
	listings, err = in.enumerateExpansions(context.Background(), "Scarlet & Violet", wantCode)
	require.NoError(t, err)
	assert.Empty(t, listings)
}

func mustParseDate(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse(releaseDateLayout, s)
	require.NoError(t, err)
	return d
}

// TestIngester_EnumerateSetCardIDs_SinglePassRegulationAll confirms
// enumeration issues a single request with regulation=all (see ADR-0010)
// and never queries any of the old regulation=1/2/3 partition values - the
// ingester's own cross-bucket dedup logic for that partition is gone
// entirely, since there's only ever one pass to dedup against.
func TestIngester_EnumerateSetCardIDs_SinglePassRegulationAll(t *testing.T) {
	cardDetailID := "16488"
	var seenRegulations []string

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/card-search/list/":
			seenRegulations = append(seenRegulations, r.URL.Query().Get("regulation"))
			if r.URL.Query().Get("pageNo") == "1" {
				_, _ = fmt.Fprintf(w, `<html><body><ul class="list"><li class="card">
					<a href="/id/card-search/detail/%s/"></a></li></ul></body></html>`, cardDetailID)
				return
			}
			w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	in := testIngester(t)
	in.client.baseURL = server.URL

	ids, _, err := in.enumerateSetCardIDs(context.Background(), "TEST"+uniqueCode(t)[:8])
	require.NoError(t, err)
	assert.Equal(t, []string{cardDetailID}, ids)
	require.NotEmpty(t, seenRegulations)
	for _, reg := range seenRegulations {
		assert.Equal(t, "all", reg, "must never query the old regulation=1/2/3 partition")
	}
}

// TestIngester_SweepRarities_ResolvesCodesPerCard confirms a card's rarity
// code is resolved by querying the results-list endpoint once per
// dynamically-parsed rarity[] filter id (including an unfamiliar/synthetic
// one never seen on the real site), not from anything on the detail page.
func TestIngester_SweepRarities_ResolvesCodesPerCard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/card-search/list/":
			if r.URL.Query().Get("pageNo") != "1" {
				w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck
				return
			}
			switch r.URL.Query().Get("rarity[]") {
			case "1":
				_, _ = fmt.Fprint(w, `<html><body><ul class="list"><li class="card"><a href="/id/card-search/detail/100/"></a></li></ul></body></html>`)
			case "999":
				_, _ = fmt.Fprint(w, `<html><body><ul class="list"><li class="card"><a href="/id/card-search/detail/200/"></a></li></ul></body></html>`)
			default:
				w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	in := testIngester(t)
	in.client.baseURL = server.URL

	byCard, incomplete, err := in.sweepRarities(context.Background(), "TEST", map[string]string{"1": "C", "999": "ZZZ"})
	require.NoError(t, err)
	assert.False(t, incomplete)
	assert.Equal(t, map[string]string{"100": "C", "200": "ZZZ"}, byCard)
}

func TestIngester_IngestSet_SweepsOnlyWhenDetailsNeeded(t *testing.T) {
	for _, tc := range []struct {
		name        string
		work        string
		extraWork   string
		wantRarity  int64
		wantDetails int64
		wantHosted  int64
	}{
		{name: "all final", work: "final"},
		{name: "review only", work: "review"},
		{name: "hosting only", work: "hosting-only", wantHosted: 1},
		{name: "one unknown", work: "final", extraWork: "unknown", wantRarity: 2, wantDetails: 1},
		{name: "one unfinished", work: "final", extraWork: "unfinished", wantRarity: 2, wantDetails: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newHostingFixture(t)
			rt := useSourceImages(f.in, servePNG)
			db, err := f.in.cards.GetGormInstance(t.Context())
			require.NoError(t, err)
			f.in.identity = service.NewCardIngestionService(f.in.transactor, f.in.sets, f.in.cards, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db)), f.in.client, crud.NewRepository[entity.CardEmbedding](db), nil, mapper.ImageHost{})
			f.in.store = nil
			require.NoError(t, ingestTestCard(f.in, t.Context(), f.set.ID, f.set.Code, "16488", "SAR"))
			card := f.card(t)
			updates := map[string]any{
				"reason": "", "image_state": "hosted", "validated_image_version": "validated",
				"hosted_image_version": "validated", "hosted_image_key": "cards/existing",
				"accepted_number": card.LocalID, "accepted_expansion_set_id": f.set.ID,
			}
			if tc.work == "review" {
				updates["reason"] = "identity-conflict"
			}
			if tc.work == "hosting-only" {
				updates["image_state"] = "validated"
				updates["hosted_image_version"] = ""
				updates["hosted_image_key"] = ""
			}
			require.NoError(t, db.Model(&entity.CardSourceRecord{}).Where("source = ? AND upstream_id = ? AND expansion_set_id = ?", entity.SourcePokemonAsia, "16488", f.set.ID).Updates(updates).Error)
			if tc.extraWork == "unfinished" {
				require.NoError(t, f.in.identity.TrackSource(t.Context(), dto.CardSourceDiscovery{ExpansionSetID: f.set.ID, Source: entity.SourcePokemonAsia, UpstreamID: "99999"}))
			}
			records, err := f.in.identity.ListSources(t.Context(), dto.CardSourceListRequest{ExpansionSetID: f.set.ID, Routine: true})
			require.NoError(t, err)
			workByID := map[string]string{}
			for _, record := range records {
				workByID[record.UpstreamID] = record.Work
			}
			require.Equal(t, tc.work, workByID["16488"])
			if tc.extraWork == "unfinished" {
				require.Equal(t, "unfinished", workByID["99999"])
			}
			if tc.wantHosted > 0 {
				f.in.store = f.store
				f.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", pngBytes).Return(nil).Once()
			}
			imagesBefore := len(rt.hosts())
			var listingRequests, rarityRequests, detailRequests atomic.Int64
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/card-search/list/":
					if r.URL.Query().Get("rarity[]") == "" {
						listingRequests.Add(1)
					} else {
						rarityRequests.Add(1)
					}
					if r.URL.Query().Get("pageNo") != "1" {
						_, _ = fmt.Fprint(w, `<html><body><ul class="list"></ul></body></html>`)
						return
					}
					_, _ = fmt.Fprint(w, `<html><body><div class="rarities"><div class="rarityOption"><input name="rarity[]" value="7"><label>SAR</label></div></div><ul class="list"><li class="card"><a href="/id/card-search/detail/16488/"></a></li>`)
					if tc.extraWork != "" {
						_, _ = fmt.Fprint(w, `<li class="card"><a href="/id/card-search/detail/99999/"></a></li>`)
					}
					_, _ = fmt.Fprint(w, `</ul></body></html>`)
				case "/card-search/detail/99999/":
					detailRequests.Add(1)
					_, _ = fmt.Fprint(w, pokemonDetailFixture)
				default:
					http.NotFound(w, r)
				}
			}))
			t.Cleanup(server.Close)
			f.in.client.baseURL = server.URL

			count, err := f.in.ingestSet(t.Context(), f.set.ID, f.set.Code)
			require.NoError(t, err)
			assert.Empty(t, f.in.failures)
			assert.Equal(t, int(tc.wantDetails), count)
			assert.Equal(t, int64(2), listingRequests.Load(), "general discovery must still run")
			assert.Equal(t, tc.wantRarity, rarityRequests.Load())
			assert.Equal(t, tc.wantDetails, detailRequests.Load())
			assert.Equal(t, tc.wantHosted, f.in.imagesHosted.Load())
			assert.Equal(t, int(tc.wantHosted+tc.wantDetails), len(rt.hosts())-imagesBefore)
			if tc.wantHosted > 0 {
				assert.NotEmpty(t, f.card(t).ImageKey, "hosting-only work must still save the hosted image")
			}
		})
	}
}

// TestIngester_IngestSet_RarityPageFailure_DoesNotFalselyReportCardsMissing
// confirms that when a rarity page fetch exhausts its retries, the cards
// that sweep couldn't reach are recorded with a message pointing at the
// incomplete sweep, not the misleading "not found under any known rarity
// filter id" (which asserts a data-shape problem that isn't what happened).

func TestIngester_IngestSet_RarityPageFailure_DoesNotFalselyReportCardsMissing(t *testing.T) {
	unresolvedID := "16488"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/card-search/list/":
			if r.URL.Query().Get("regulation") == "all" && r.URL.Query().Get("pageNo") == "1" {
				_, _ = fmt.Fprintf(w, `<html><body>
					<div class="rarities"><div class="rarityOption"><input name="rarity[]" value="1"><label>C</label></div></div>
					<ul class="list"><li class="card"><a href="/id/card-search/detail/%s/"></a></li></ul>
					</body></html>`, unresolvedID)
				return
			}
			if r.URL.Query().Get("rarity[]") == "1" && r.URL.Query().Get("pageNo") == "1" {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck

		case "/card-search/detail/" + unresolvedID + "/":
			w.Write([]byte(pokemonDetailFixture)) //nolint:errcheck

		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	in := testIngester(t)
	in.client.baseURL = server.URL
	game, err := in.upsertGame(context.Background())
	require.NoError(t, err)
	in.gameID = game.ID
	locale, err := in.upsertLocale(context.Background(), "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(context.Background(), game.ID, "Test Series "+uniqueCode(t))
	require.NoError(t, err)
	set, err := in.upsertExpansionSet(context.Background(), game.ID, locale.ID, series.ID, expansionListing{
		Code: uniqueCode(t), Name: "Set", ReleaseDate: mustParseDate(t, "01-01-2026"),
	})
	require.NoError(t, err)

	count, err := in.ingestSet(context.Background(), set.ID, "RARITYFAIL"+uniqueCode(t)[:8])
	require.NoError(t, err)
	assert.Equal(t, 0, count, "the card must not be ingested with an unresolved rarity")

	in.failuresMu.Lock()
	defer in.failuresMu.Unlock()
	var cardFailure *IngestFailure
	for i := range in.failures {
		if in.failures[i].CardID == unresolvedID {
			cardFailure = &in.failures[i]
		}
	}
	require.NotNil(t, cardFailure, "the unresolved card must still be recorded as a failure")
	assert.Contains(
		t, cardFailure.Err.Error(), "sweep",
		"the message must point at the incomplete sweep, not falsely claim the card is absent from every rarity bucket",
	)
}

// TestIngester_IngestSet_CardNotFoundUnderAnyRarity_LogsAndContinues
// confirms a card enumerated via regulation=all but not returned by any
// known rarity[] filter id is recorded as a failure and does not block
// ingestion of the rest of the set.
func TestIngester_IngestSet_CardNotFoundUnderAnyRarity_LogsAndContinues(t *testing.T) {
	resolvableID := "16488"
	unresolvableID := "99999"

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/card-search/list/":
			q := r.URL.Query()
			switch {
			case q.Get("pageNo") != "1":
				w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck
			case q.Get("rarity[]") == "":
				// The single enumeration pass: both cards, plus the
				// rarity[] filter widget with just one known code.
				_, _ = fmt.Fprintf(w, `<html><body>
					<div class="rarities"><div class="rarityOption">
						<input type="checkbox" name="rarity[]" value="1"><label for="rarity_1">C</label>
					</div></div>
					<ul class="list">
						<li class="card"><a href="/id/card-search/detail/%s/"></a></li>
						<li class="card"><a href="/id/card-search/detail/%s/"></a></li>
					</ul>
					</body></html>`, resolvableID, unresolvableID)
			case q.Get("rarity[]") == "1":
				_, _ = fmt.Fprintf(w, `<html><body><ul class="list"><li class="card">
					<a href="/id/card-search/detail/%s/"></a></li></ul></body></html>`, resolvableID)
			default:
				w.Write([]byte(`<html><body><ul class="list"></ul></body></html>`)) //nolint:errcheck
			}
		case "/card-search/detail/" + resolvableID + "/":
			w.Write([]byte(pokemonDetailFixture)) //nolint:errcheck
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(server.Close)

	in := testIngester(t)
	in.client.baseURL = server.URL
	game, err := in.upsertGame(context.Background())
	require.NoError(t, err)
	in.gameID = game.ID
	locale, err := in.upsertLocale(context.Background(), "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(context.Background(), game.ID, "Test Series "+uniqueCode(t))
	require.NoError(t, err)
	set, err := in.upsertExpansionSet(context.Background(), game.ID, locale.ID, series.ID, expansionListing{
		Code: uniqueCode(t), Name: "Set", ReleaseDate: mustParseDate(t, "01-01-2026"),
	})
	require.NoError(t, err)

	count, err := in.ingestSet(context.Background(), set.ID, "TEST"+uniqueCode(t)[:8])
	require.NoError(t, err)
	assert.Equal(t, 1, count, "the resolvable card must still be ingested despite the other one failing")

	require.Len(t, in.failures, 1)
	assert.Equal(t, unresolvableID, in.failures[0].CardID)
}

// TestIngester_IngestCard_CorrectsRarityReferenceOnRerun confirms
// re-ingesting the same card after its resolved rarity code changes (as a
// corrected re-run following ticket 11's fix would) updates the existing
// Card row's rarity reference in place, rather than creating a duplicate
// Card or Rarity row.

// TestStaleRegulationMarkCodes_IsRegulationMarkLetterRange pins
// CleanupStaleRarities' real candidate set to exactly the observed
// Regulation Mark letters that can never be a real Kelangkaan rarity code
// (A and C are excluded - see the var's own doc comment) - a regression
// guard against an accidental edit widening or narrowing what a live run is
// allowed to delete.
func TestStaleRegulationMarkCodes_IsRegulationMarkLetterRange(t *testing.T) {
	assert.Equal(t, []string{"B", "D", "E", "F", "G", "H", "I", "J"}, staleRegulationMarkCodes)
}

// TestIngester_CleanupRaritiesByCode_DeletesUnreferencedRow confirms an
// unreferenced candidate-coded rarity row (as the pre-fix bug would have
// left behind once a corrected re-ingestion moves its Cards onto the real
// rarity code) is deleted. Uses an isolated, uniquely-generated code rather
// than a real staleRegulationMarkCodes letter, since this package's shared,
// non-truncated test DB (see testdb_test.go) may already carry real ingested
// data referencing every one of those letters.
func TestIngester_CleanupRaritiesByCode_DeletesUnreferencedRow(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	in.gameID = game.ID

	code := "STALE" + uniqueCode(t)[:8]
	_, err = in.resolveRarityID(ctx, code)
	require.NoError(t, err)

	results, err := in.cleanupRaritiesByCode(ctx, []string{code})
	require.NoError(t, err)

	found := findCleanupResult(t, results, code)
	assert.True(t, found.Deleted)

	rows, err := in.rarities.FindAll(ctx, crud.Specification[entity.Rarity]{Model: entity.Rarity{GameID: game.ID, Code: code}})
	require.NoError(t, err)
	assert.Empty(t, rows, "the stale row must actually be deleted")
}

// TestIngester_CleanupRaritiesByCode_KeepsReferencedRow confirms a
// candidate-coded rarity row still referenced by a Card is reported, not
// deleted - deleting it would dangle that Card's rarity_id.
func TestIngester_CleanupRaritiesByCode_KeepsReferencedRow(t *testing.T) {
	in := testIngester(t)
	ctx := context.Background()

	game, err := in.upsertGame(ctx)
	require.NoError(t, err)
	in.gameID = game.ID
	locale, err := in.upsertLocale(ctx, "id")
	require.NoError(t, err)
	series, err := in.upsertSeries(ctx, game.ID, "Test Series "+uniqueCode(t))
	require.NoError(t, err)
	set, err := in.upsertExpansionSet(ctx, game.ID, locale.ID, series.ID, expansionListing{
		Code: uniqueCode(t), Name: "Set", ReleaseDate: mustParseDate(t, "01-01-2026"),
	})
	require.NoError(t, err)

	code := "STALE" + uniqueCode(t)[:8]
	rarityID, err := in.resolveRarityID(ctx, code)
	require.NoError(t, err)
	card := mapCard(cardDetail{LocalID: uniqueCode(t)[:8], Category: categoryTrainer}, set.ID, rarityID, "", nil)
	_, err = in.cards.Insert(ctx, card)
	require.NoError(t, err)

	results, err := in.cleanupRaritiesByCode(ctx, []string{code})
	require.NoError(t, err)

	found := findCleanupResult(t, results, code)
	assert.False(t, found.Deleted)
	assert.GreaterOrEqual(t, found.CardCount, 1)

	rows, err := in.rarities.FindAll(ctx, crud.Specification[entity.Rarity]{Model: entity.Rarity{GameID: game.ID, Code: code}})
	require.NoError(t, err)
	require.Len(t, rows, 1, "the referenced row must not be deleted")
	assert.Equal(t, rarityID, rows[0].ID)
}

// TestIngester_CleanupStaleRarities_RunsAgainstRealCodes smoke-tests the
// exported entrypoint end-to-end against the real staleRegulationMarkCodes
// list; the delete-vs-report logic itself is covered in isolation by
// TestIngester_CleanupRaritiesByCode_* above.
func TestIngester_CleanupStaleRarities_RunsAgainstRealCodes(t *testing.T) {
	in := testIngester(t)

	results, err := in.CleanupStaleRarities(context.Background())
	require.NoError(t, err)
	for _, r := range results {
		assert.Contains(t, staleRegulationMarkCodes, r.Code)
	}
}

func findCleanupResult(t *testing.T, results []CleanupResult, code string) CleanupResult {
	t.Helper()
	for _, r := range results {
		if r.Code == code {
			return r
		}
	}
	t.Fatalf("no CleanupResult found for code %q", code)
	return CleanupResult{}
}

// TestIngester_SyncExpansionSets_ListingOnly proves the lightweight mode
// upserts Series/Expansion Sets (create-or-update, image URL included) and
// never requests anything under /card-search/list/ or /card-search/detail/.
func TestIngester_SyncExpansionSets_ListingOnly(t *testing.T) {
	setCode := "MA" + uniqueCode(t)[:8]
	imageURL := "https://asia.pokemon-card.com/id/products/MATL_PKG_IDN.png"

	var cardCrawlRequests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/card-search/" {
			cardCrawlRequests.Add(1)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("pageNo") != "1" {
			w.Write([]byte(`<html><body></body></html>`)) //nolint:errcheck
			return
		}
		_, _ = fmt.Fprintf(w, `<html><body><ul class="expansionList"><li class="expansion">
			<a class="expansionLink" href="/id/card-search/list/?expansionCodes=%s">
			<div class="leftColumn"><div class="imageContainer"><img src="%s"></div></div>
			<div class="seriesBlock"><span class="series">Evolusi Mega</span></div>
			<h3 class="expansionTitle">Test Set</h3>
			<time class="relaseDate" datetime="01-15-2026"></time>
			</a></li></ul></body></html>`, setCode, imageURL)
	}))
	t.Cleanup(server.Close)

	db := testDB(t)
	t.Cleanup(func() {
		db.Where("code = ?", setCode).Delete(&entity.ExpansionSet{}) //nolint:errcheck
	})

	in := NewIngester(db, nil, 0)
	in.client.limiter = rate.NewLimiter(rate.Inf, 0)
	in.client.baseURL = server.URL

	// Run twice: the second run observes the cover without rewriting metadata.
	for range 2 {
		summary, err := in.SyncExpansionSets(context.Background(), "", "")
		require.NoError(t, err)
		assert.Equal(t, 1, summary.Sets)
		assert.Zero(t, summary.Cards)
		assert.Zero(t, summary.Rarities)
	}
	assert.Zero(t, cardCrawlRequests.Load(), "lightweight sync must not fetch any card-search list/detail page")

	set, err := in.sets.FindFirst(context.Background(), crud.Specification[entity.ExpansionSet]{
		Model: entity.ExpansionSet{GameID: in.gameID, Code: setCode},
	})
	require.NoError(t, err)
	require.False(t, set.IsZero())
	assert.Equal(t, imageURL, set.SourceImageURL)
}
