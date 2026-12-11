package routes

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogWorkerRemembersSourceRecords(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "source-test"})
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	// Seed shared lookups so the concurrent writes test Card identity, not catalog bootstrap.
	var game entity.Game
	require.NoError(t, api.db.Where("slug = ?", "pokemon-tcg").First(&game).Error)
	require.NoError(t, api.db.Create(&entity.Locale{Code: "id"}).Error)
	require.NoError(t, api.db.Create(&entity.Rarity{GameID: game.ID, Code: "RR", Name: "Double Rare"}).Error)
	collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"001/100", "R/RGB"}, "v1"))
	in := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
	var operationErr error
	run := func(ctx context.Context) error {
		group, ctx := errgroup.WithContext(ctx)
		for range 2 {
			group.Go(func() error {
				report, err := in.Run(ctx, tcgcollector.Options{Apply: true})
				if err != nil {
					return err
				}
				sets, cards := report.Failures()
				if sets+cards > 0 {
					return fmt.Errorf("Collector failures: %v", report)
				}
				return nil
			})
		}
		operationErr = group.Wait()
		return operationErr
	}
	// Exercise the worker admission and transaction context, not a test-only identity writer.
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: "ingest-asia", Run: run}}, "source-test")
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.True(t, admitted.Admitted)
	worker.Wait()
	require.NoError(t, operationErr)
	require.Equal(t, "success", catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.State)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	path := "/admin/card-source-records?expansionSetId=" + set.ID.String()
	response := api.Get(path, c.bearerHeader)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var first struct {
		Data []struct {
			UpstreamID string `json:"upstreamId"`
			Number     string `json:"number"`
			CardID     string `json:"cardId"`
			Reason     string `json:"reason"`
		} `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &first))
	require.Len(t, first.Data, 2)
	assert.Equal(t, "1", first.Data[0].UpstreamID)
	assert.Equal(t, "001/100", first.Data[0].Number)
	assert.NotEmpty(t, first.Data[0].CardID)
	assert.Equal(t, "R/RGB", first.Data[1].Number)
	assert.NotContains(t, response.Body.String(), "raw")
	_, err := in.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	assert.JSONEq(t, response.Body.String(), api.Get(path, c.bearerHeader).Body.String())
	assert.Equal(t, http.StatusNotFound, api.Get(path).Code)
	assert.Equal(t, http.StatusNotFound, api.Get(path, bearer(api.tokenFor(t, "reader@example.com"))).Code)
}

func sourceEvidence(t *testing.T, api testAPI, token string, setID uuid.UUID) []dto.CardSourceRecord {
	t.Helper()
	response := api.Get("/admin/card-source-records?expansionSetId="+setID.String(), token)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var out struct {
		Data []dto.CardSourceRecord `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	return out.Data
}

func asiaFixtureClient(t *testing.T, numbers map[string]string) {
	t.Helper()
	expansions := collectorFixture(t, "catalog-asia-expansions.html")
	list := ""
	details := map[string]string{}
	for id, number := range numbers {
		list += strings.ReplaceAll(collectorFixture(t, "catalog-asia-list.html"), "/101/", "/"+id+"/")
		detail := strings.ReplaceAll(collectorFixture(t, "catalog-asia-card.html"), "001/100", number)
		details["/id/card-search/detail/"+id+"/"] = strings.ReplaceAll(detail, "<section", `<h3 class="commonHeader">Energi Dasar</h3><section`)
	}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := "<html></html>"
		switch {
		case details[r.URL.Path] != "":
			body = details[r.URL.Path]
		case r.URL.Query().Get("pageNo") == "1" && strings.Contains(r.URL.Path, "/list/"):
			body = list
		case r.URL.Query().Get("pageNo") == "1":
			body = expansions
		}
		_, err := w.Write([]byte(body))
		assert.NoError(t, err)
	}))
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	previous := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: transport, Timeout: 5 * time.Second}
	t.Cleanup(func() { http.DefaultClient = previous; transport.CloseIdleConnections(); server.Close() })
}

func TestCatalogSourcesShareSafeIdentitiesAndHoldUnprovenOnes(t *testing.T) {
	for _, tc := range []struct {
		name, number, numericOwner   string
		exact, admin, multiple, held bool
	}{
		{name: "numeric equivalence", number: "1/100"},
		{name: "Admin metadata", number: "001/100", admin: true},
		{name: "DAR exact with unrelated Collector number", number: "DAR", exact: true},
		{name: "DAR exact after numeric promotion", number: "DAR", numericOwner: entity.SourcePokemonAsia, exact: true},
		{name: "unproven DAR after numeric promotion", number: "DAR", numericOwner: entity.SourcePokemonAsia, held: true},
		{name: "two numeric matches", number: "001/100", multiple: true, held: true},
		{name: "reused promo number", number: "M-P", held: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "identity-test"})
			c := api.seedAdminCatalog(t)
			dir := prepareCollectorFixture(t, api)
			collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"001/100"}, "v1"))
			collector := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
			report, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
			require.NoError(t, err)
			sf, cf := report.Failures()
			require.Zero(t, sf+cf)
			var set entity.ExpansionSet
			require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
			var numeric entity.Card
			require.NoError(t, api.db.Where("expansion_set_id = ?", set.ID).First(&numeric).Error)
			target := numeric
			if tc.numericOwner != "" {
				require.NoError(t, api.db.Model(&numeric).Update("updated_by", tc.numericOwner).Error)
			}
			if tc.admin {
				require.NoError(t, api.db.Model(&numeric).Updates(map[string]any{"updated_by": entity.SourceAdmin, "name": "Admin name"}).Error)
			}
			if tc.exact || tc.multiple {
				target.ID = uuid.Nil
				target.LocalID = "DAR"
				if tc.multiple {
					target.LocalID = "1"
				}
				target.CreatedBy, target.UpdatedBy = entity.SourcePokemonAsia, entity.SourcePokemonAsia
				require.NoError(t, api.db.Create(&target).Error)
			}
			asiaFixtureClient(t, map[string]string{"101": tc.number})
			asia := pokemonasia.NewIngester(api.db, nil, 0)
			worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: "ingest-asia", Run: func(ctx context.Context) error {
				summary, err := asia.Run(ctx, "", "AS4D")
				if err != nil {
					return err
				}
				if len(summary.Failures) > 0 {
					return fmt.Errorf("Asia failures: %v", summary.Failures)
				}
				return nil
			}}}, "identity-test")
			handler = worker.Handler()
			for range 2 {
				admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
				require.True(t, admitted.Admitted)
				worker.Wait()
				require.Equal(t, "success", catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.State)
				records := sourceEvidence(t, api, c.bearerHeader, set.ID)
				require.Len(t, records, 2)
				official := records[0]
				assert.Equal(t, entity.SourcePokemonAsia, official.Source)
				assert.Equal(t, "101", official.UpstreamID)
				assert.Equal(t, tc.number, official.Number)
				if tc.held {
					assert.Nil(t, official.CardID)
					assert.NotEmpty(t, official.Reason)
				} else {
					require.NotNil(t, official.CardID)
					assert.Equal(t, target.ID, *official.CardID)
					assert.Empty(t, official.Reason)
					response := api.Get("/admin/cards?expansionSetId="+set.ID.String()+"&localId="+target.LocalID, c.bearerHeader)
					require.Equal(t, http.StatusOK, response.Code, response.Body.String())
					want := "Official Asia Card"
					if tc.exact {
						want = target.Name
					}
					if tc.admin {
						want = "Admin name"
					}
					assert.Contains(t, response.Body.String(), want)
				}
			}
		})
	}
}

func TestCatalogNewSourceRecordCannotTakeAnExistingSourceLink(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	original := collectorFixtureList(t, []string{"001/100"}, "v1")
	collectorFixtureFile(t, dir, "sets-1-fixture.html", original)
	collector := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
	_, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	before := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, before, 1)
	replacement := strings.ReplaceAll(original, `data-card-id="1"`, `data-card-id="2"`)
	replacement = strings.ReplaceAll(replacement, "/cards/1/fixture", "/cards/2/fixture")
	collectorFixtureFile(t, dir, "sets-1-fixture.html", replacement)
	for range 2 {
		report, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
		require.NoError(t, err)
		sf, cf := report.Failures()
		require.Zero(t, sf+cf)
		after := sourceEvidence(t, api, c.bearerHeader, set.ID)
		require.Len(t, after, 2)
		// The review version covers the whole set, including the new source.
		before[0].ReviewVersion = after[0].ReviewVersion
		assert.Equal(t, before[0], after[0])
		assert.Nil(t, after[1].CardID)
		assert.Equal(t, "number-reused-by-source", after[1].Reason)
	}
}

func TestCatalogRoutineSelectionOmitsRawEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "DAR", Name: "Final energy", Category: "Energi", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, Raw: strings.Repeat("card evidence", 10000), ImageKey: "hosted", ImageVersion: "validated"}
	require.NoError(t, api.db.Create(&card).Error)
	record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "selection", ExpansionSetID: c.set.ID, Number: "DAR", CardID: &card.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "DAR", ObservedCard: card, ImageState: "hosted", ValidatedImageVersion: "validated", HostedImageVersion: "validated", HostedImageKey: "hosted"}
	require.NoError(t, api.db.Create(&record).Error)
	var statements []string
	require.NoError(t, api.db.Callback().Query().After("gorm:query").Register("test:selection_sql", func(tx *gorm.DB) {
		statements = append(statements, tx.Statement.SQL.String())
	}))
	identity := resolutionIngester(api)
	selected, err := identity.ListSources(t.Context(), dto.CardSourceListRequest{ExpansionSetID: c.set.ID, Routine: true})
	require.NoError(t, err)
	require.Len(t, selected, 1)
	assert.True(t, selected[0].Final)
	assert.Equal(t, "final", selected[0].Work)
	assert.Empty(t, selected[0].ReviewVersion)
	require.NotEmpty(t, statements)
	for _, sql := range statements {
		assert.NotContains(t, sql, "SELECT *", sql)
		assert.NotContains(t, sql, `"raw"`, sql)
		assert.NotContains(t, sql, `"observed_card"`, sql)
		assert.NotContains(t, sql, `"decision_history"`, sql)
	}
	require.NoError(t, api.db.Callback().Query().Remove("test:selection_sql"))
	full := sourceEvidence(t, api, c.bearerHeader, c.set.ID)
	require.Len(t, full, 1)
	assert.NotEmpty(t, full[0].ReviewVersion)
	var stored entity.CardSourceRecord
	require.NoError(t, api.db.First(&stored, "id = ?", record.ID).Error)
	assert.Equal(t, card.Raw, stored.ObservedCard.Raw)
}

func TestCatalogChangedSourceKeepsItsAcceptedIdentity(t *testing.T) {
	for _, change := range []string{"number changed", "set changed", "padding only"} {
		t.Run(change, func(t *testing.T) {
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				t.Errorf("completed Collector work must not request an image: %s", r.URL.Path)
				w.WriteHeader(http.StatusServiceUnavailable)
			})
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			dir := prepareCollectorFixture(t, api)
			original := collectorFixtureList(t, []string{"001/100"}, "v1")
			collectorFixtureFile(t, dir, "sets-1-fixture.html", original)
			collector := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
			_, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
			require.NoError(t, err)
			var set entity.ExpansionSet
			require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
			before := sourceEvidence(t, api, c.bearerHeader, set.ID)
			require.Len(t, before, 1)
			require.NotNil(t, before[0].CardID)
			accepted := api.cardRow(t, *before[0].CardID)
			require.NoError(t, api.db.Model(&accepted).Updates(map[string]any{"image_key": "accepted-image", "image_version": "accepted-version"}).Error)
			require.NoError(t, api.db.Model(&entity.CardSourceRecord{}).Where("id = ?", before[0].ID).Updates(map[string]any{"image_state": "hosted", "validated_image_version": "accepted-version", "hosted_image_version": "accepted-version", "hosted_image_key": "accepted-image"}).Error)
			if change == "set changed" {
				collectorFixtureFile(t, dir, "sets-id.html", strings.ReplaceAll(collectorFixture(t, "catalog-collector-sets.html"), "AS4Di", "AS5Ai"))
			} else {
				number := "002/100"
				if change == "padding only" {
					number = "1/100"
				}
				collectorFixtureFile(t, dir, "sets-1-fixture.html", strings.ReplaceAll(original, "001/100", number))
			}
			require.NoError(t, os.Remove(filepath.Join(dir, "cards-1-fixture.html")))
			for range 2 {
				report, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
				require.NoError(t, err)
				sf, cf := report.Failures()
				require.Zero(t, sf+cf)
				after := sourceEvidence(t, api, c.bearerHeader, set.ID)
				require.Len(t, after, 1)
				assert.Equal(t, before[0].CardID, after[0].CardID)
				assert.Equal(t, before[0].AcceptedNumber, after[0].AcceptedNumber)
				if change == "padding only" {
					assert.Empty(t, after[0].Reason)
					assert.Equal(t, "check-asia", after[0].Work)
				} else {
					assert.Equal(t, "source-identity-changed", after[0].Reason)
					assert.Equal(t, "review", after[0].Work)
				}
				assert.Equal(t, "accepted-version", after[0].ValidatedImageVersion)
				assert.Equal(t, "accepted-version", after[0].HostedImageVersion)
				current := api.cardRow(t, accepted.ID)
				assert.Equal(t, accepted.LocalID, current.LocalID)
				assert.Equal(t, accepted.Name, current.Name)
				assert.Equal(t, "accepted-image", current.ImageKey)
				assert.Equal(t, "accepted-version", current.ImageVersion)
				response := api.Get("/admin/cards?expansionSetId="+set.ID.String()+"&localId=001", c.bearerHeader)
				require.Equal(t, http.StatusOK, response.Code, response.Body.String())
				assert.Contains(t, response.Body.String(), before[0].CardID.String())
			}
		})
	}
}

func TestCatalogAsiaHoldsAllReusedNumbersBeforeCreatingCards(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "reused-test"})
	c := api.seedAdminCatalog(t)
	asiaFixtureClient(t, map[string]string{"101": "389", "102": "389", "103": "390"})
	asia := pokemonasia.NewIngester(api.db, nil, 0)
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: "ingest-asia", Run: func(ctx context.Context) error {
		summary, err := asia.Run(ctx, "", "AS4D")
		if err != nil {
			return err
		}
		if len(summary.Failures) > 0 {
			return fmt.Errorf("Asia failures: %v", summary.Failures)
		}
		return nil
	}}}, "reused-test")
	handler = worker.Handler()
	for range 2 {
		admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
		require.True(t, admitted.Admitted)
		worker.Wait()
		require.Equal(t, "success", catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.State)
		var set entity.ExpansionSet
		require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
		records := sourceEvidence(t, api, c.bearerHeader, set.ID)
		require.Len(t, records, 3)
		for _, record := range records {
			if record.UpstreamID == "103" {
				require.NotNil(t, record.CardID)
				continue
			}
			assert.Nil(t, record.CardID)
			assert.Equal(t, "number-reused-by-source", record.Reason)
		}
		assert.Equal(t, http.StatusNotFound, api.Get("/admin/cards?expansionSetId="+set.ID.String()+"&localId=389", c.bearerHeader).Code)
	}
}

func TestCatalogDeletingCardKeepsItsSourceEvidence(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"001/100"}, "v1"))
	collector := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
	_, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	before := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, before, 1)
	require.NotNil(t, before[0].CardID)
	api.store.EXPECT().Delete(mock.Anything, mock.Anything).Return(nil).Once()
	response := api.Delete("/admin/cards/"+before[0].CardID.String(), c.bearerHeader)
	require.Equal(t, http.StatusNoContent, response.Code, response.Body.String())
	after := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, after, 1)
	assert.Equal(t, before[0].ID, after[0].ID)
	assert.Nil(t, after[0].CardID)
	assert.Equal(t, before[0].AcceptedNumber, after[0].AcceptedNumber)
	assert.Equal(t, "linked-card-deleted", after[0].Reason)
	report, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	sf, cf := report.Failures()
	require.Zero(t, sf+cf)
	assert.Equal(t, http.StatusNotFound, api.Get("/admin/cards?expansionSetId="+set.ID.String()+"&localId=001", c.bearerHeader).Code)
}

func TestCatalogReusesConfirmedSamePlatformLinks(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	original := collectorFixtureList(t, []string{"001/100"}, "v1")
	collectorFixtureFile(t, dir, "sets-1-fixture.html", original)
	collector := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir))
	_, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
	require.NoError(t, err)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	before := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, before, 1)
	// This fixture represents an already confirmed same-print decision, not automatic number matching.
	second := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "2", ExpansionSetID: set.ID, Number: "001/100", ReferenceURL: "https://www.tcgcollector.com/cards/2/fixture", CardID: before[0].CardID, AcceptedNumber: "001/100", AcceptedExpansionSetID: &set.ID}
	require.NoError(t, api.db.Create(&second).Error)
	another := strings.ReplaceAll(original, `data-card-id="1"`, `data-card-id="2"`)
	another = strings.ReplaceAll(another, "/cards/1/fixture", "/cards/2/fixture")
	collectorFixtureFile(t, dir, "sets-1-fixture.html", original+another)
	for range 2 {
		report, err := collector.Run(t.Context(), tcgcollector.Options{Apply: true})
		require.NoError(t, err)
		sf, cf := report.Failures()
		require.Zero(t, sf+cf)
		records := sourceEvidence(t, api, c.bearerHeader, set.ID)
		require.Len(t, records, 2)
		for _, record := range records {
			assert.Equal(t, before[0].CardID, record.CardID)
			assert.Empty(t, record.Reason)
		}
	}
}
