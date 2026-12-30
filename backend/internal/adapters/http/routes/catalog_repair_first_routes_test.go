package routes

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	"github.com/itsLeonB/ezutil/v2"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestCatalogWorkerSharesDiscoveryAndRepairsBeforeCreates(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		workingImage, failedDetail bool
		mode                       string
	}{
		{name: "working Collector fallback", workingImage: true},
		{name: "missing Collector image"},
		{name: "partial discovery keeps repairs", workingImage: true, failedDetail: true},
		{name: "incomplete discovery does not count comparisons as creates", workingImage: true, failedDetail: true, mode: "comparison-outage"},
		{name: "Collector outage leaves Asia creates unfinished", workingImage: true, mode: "collector-outage"},
		{name: "storage failure recovers on same run", workingImage: true, mode: "storage"},
		{name: "logo outage keeps later asset hosting", workingImage: true, mode: "logo-outage"},
		{name: "cover outage keeps independent discovery", workingImage: true, mode: "cover-outage"},
		{name: "reused number keeps fetch failure visible", workingImage: true, mode: "reused-outage"},
		{name: "Asia outage keeps completed Collector image repair", mode: "fallback-outage"},
		{name: "retains Collector fallback when Asia is absent", workingImage: true, mode: "fallback"},
		{name: "missing image tries Asia then Collector", mode: "fallback"},
		{name: "Asia without image falls back to Collector", workingImage: true, mode: "asia-missing"},
		{name: "validated Asia needs hosting only", workingImage: true, mode: "hosting"},
		{name: "Admin metadata stays protected", workingImage: true, mode: "admin"},
		{name: "review hold does not block repair", workingImage: true, mode: "review"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "repair-test"})
			c := api.seedAdminCatalog(t)
			prepareCollectorFixture(t, api)
			var game entity.Game
			require.NoError(t, api.db.Where("slug = ?", "pokemon-tcg").First(&game).Error)
			set := entity.ExpansionSet{GameID: game.ID, LocaleID: c.set.LocaleID, Code: "AS4D", Name: "Collector set", SourceLogoURL: "https://static.tcgcollector.com/fixture/set-logo", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector, Published: true}
			require.NoError(t, api.db.Create(&set).Error)
			body, err := os.ReadFile("testdata/duplicate-reviews/darkness-asia.png")
			require.NoError(t, err)
			newBody, err := os.ReadFile("testdata/duplicate-reviews/fire-collector.png")
			require.NoError(t, err)
			version := fmt.Sprintf("%x", sha256.Sum256(body))
			card := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Collector Card", Category: "Pokémon", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector, ImageKey: "working-fallback", ImageVersion: version, SourceImageURL: "https://static.tcgcollector.com/fixture/collector-image-v1"}
			if !tc.workingImage {
				card.ImageKey, card.ImageVersion, card.SourceImageURL = "", "", ""
			}
			if tc.mode == "admin" {
				card.UpdatedBy = entity.SourceAdmin
			}
			if tc.mode == "asia-missing" || tc.mode == "hosting" {
				card.UpdatedBy, card.Name = entity.SourcePokemonAsia, "Official Asia Card"
			}
			require.NoError(t, api.db.Create(&card).Error)
			record := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "1", ExpansionSetID: set.ID, Number: "002/100", CardID: &card.ID, AcceptedExpansionSetID: &set.ID, AcceptedNumber: "002/100", ImageURL: card.SourceImageURL, ImageState: "hosted", ValidatedImageVersion: version, HostedImageVersion: version, HostedImageKey: card.ImageKey}
			if !tc.workingImage {
				record.ImageState, record.ValidatedImageVersion, record.HostedImageVersion = "missing", "", ""
			}
			require.NoError(t, api.db.Create(&record).Error)
			if tc.mode == "asia-missing" || tc.mode == "hosting" {
				asia := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "102", ExpansionSetID: set.ID, Number: "002/100", CardID: &card.ID, AcceptedExpansionSetID: &set.ID, AcceptedNumber: "002/100", ImageURL: "https://asia.pokemon-card.com/fixture/asia-102", ImageState: "missing"}
				if tc.mode == "hosting" {
					asia.ImageState, asia.ValidatedImageVersion = "validated", version
				}
				require.NoError(t, api.db.Create(&asia).Error)
			}
			if tc.mode == "review" {
				require.NoError(t, api.db.Create(&entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "101", ExpansionSetID: set.ID, Number: "001/100", Reason: "number-reused-by-source", ReusedNumber: true}).Error)
			}
			previous := config.Global
			config.Global = &config.Config{Gemini: config.Gemini{APIKey: "unused-fixture-key"}}
			t.Cleanup(func() { config.Global = previous })

			recovered := false
			api.store.EXPECT().Get(mock.Anything, "working-fallback").RunAndReturn(func(context.Context, string) ([]byte, error) {
				if (tc.mode == "reused-outage" || tc.mode == "comparison-outage") && !recovered {
					return nil, errors.New("private comparison storage outage")
				}
				return body, nil
			}).Maybe()
			api.store.EXPECT().Get(mock.Anything, "expansion-sets/"+set.ID.String()).Return(body, nil).Maybe()
			var mu sync.Mutex
			requests := map[string]int{}
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests[r.URL.Path+"?"+r.URL.RawQuery]++
				requestNumber := requests[r.URL.Path+"?"+r.URL.RawQuery]
				mu.Unlock()
				response := ""
				switch {
				case strings.HasPrefix(r.URL.Path, "/fixture/"):
					if r.URL.Path == "/fixture/asia-101" && tc.mode == "reused-outage" && !recovered {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					if r.URL.Path == "/fixture/asia-102" {
						if tc.mode == "fallback-outage" {
							w.WriteHeader(http.StatusServiceUnavailable)
							return
						}
						if tc.mode == "fallback" || tc.mode == "asia-missing" {
							w.WriteHeader(http.StatusNotFound)
							return
						}
						var count int64
						assert.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
						if requestNumber == 1 {
							assert.Equal(t, int64(1), count, "repair image work must precede new Card insertion")
						}
					}
					image := body
					if r.URL.Path == "/fixture/asia-101" || r.URL.Path == "/fixture/asia-103" || r.URL.Path == "/fixture/asia-104" {
						image = newBody
					}
					_, err := w.Write(image)
					assert.NoError(t, err)
					return
				case strings.Contains(r.URL.Path, "/detail/"):
					if strings.Contains(r.URL.Path, "/103/") && !recovered {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					response = collectorFixture(t, "catalog-asia-card.html")
					if strings.Contains(r.URL.Path, "/103/") {
						response = strings.ReplaceAll(strings.ReplaceAll(response, "001/100", "003/100"), "asia-101", "asia-103")
					}
					if strings.Contains(r.URL.Path, "/104/") {
						number := "004/100"
						if tc.mode == "reused-outage" {
							number = "001/100"
						}
						response = strings.ReplaceAll(strings.ReplaceAll(response, "001/100", number), "asia-101", "asia-104")
					}
					if strings.Contains(r.URL.Path, "/102/") {
						response = strings.ReplaceAll(strings.ReplaceAll(response, "001/100", "002/100"), "asia-101", "asia-102")
					}
				case strings.Contains(r.URL.Path, "/list/") && r.URL.Query().Get("pageNo") == "1":
					first := collectorFixture(t, "catalog-asia-list.html")
					response = first + strings.ReplaceAll(first, "/101/", "/102/")
					if (!tc.workingImage && tc.mode != "fallback-outage") || tc.mode == "reused-outage" {
						response += strings.ReplaceAll(first, "/101/", "/104/")
					}
					if tc.failedDetail && !recovered {
						response += strings.ReplaceAll(first, "/101/", "/103/")
					}
				case r.URL.Query().Get("pageNo") == "1":
					response = collectorFixture(t, "catalog-asia-expansions.html")
					if tc.mode == "cover-outage" {
						response = strings.Replace(response, `<span class="series">`, `<div class="leftColumn"><div class="imageContainer"><img src="https://asia.pokemon-card.com/fixture/set-cover"></div></div><span class="series">`, 1)
					}
				}
				_, err := w.Write([]byte(response))
				assert.NoError(t, err)
			})
			transport := http.DefaultTransport.(*http.Transport)
			dial := transport.DialContext
			transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
				if addr == server.Listener.Addr().String() {
					return (&net.Dialer{}).DialContext(ctx, network, addr)
				}
				return dial(ctx, network, addr)
			}
			oldClient := http.DefaultClient
			http.DefaultClient = &http.Client{Transport: http.DefaultTransport}
			t.Cleanup(func() { http.DefaultClient = oldClient })
			pages := mocks.NewMockPageSource(t)
			// The Collector listing is an external interaction, not a test step that writes Cards.
			pages.EXPECT().Fetch(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, url string) ([]byte, error) {
				if strings.Contains(url, "/sets/1/fixture") {
					var count int64
					assert.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
					// A later run starts with the two Cards from the first run.
					mu.Lock()
					firstRun := requests["collector-list"] == 0
					requests["collector-list"]++
					mu.Unlock()
					if firstRun {
						assert.Equal(t, int64(1), count, "both sources must finish discovery before new Cards are inserted")
					}
				}

				if strings.Contains(url, "/sets/1/fixture") {
					if tc.mode == "collector-outage" {
						return nil, errors.New("private Collector listing outage")
					}
					listing := collectorFixtureList(t, []string{"002/100"}, "v1")
					if !tc.workingImage && tc.mode != "fallback" && tc.mode != "fallback-outage" {
						listing = strings.ReplaceAll(listing, "https://static.tcgcollector.com/fixture/collector-image-v1", "")
					}
					return []byte(listing), nil
				}
				assert.Equal(t, "https://www.tcgcollector.com/sets/id", url, "linked Collector Cards need no detail fetch")
				mu.Lock()
				requests["collector-sets"]++
				mu.Unlock()
				return []byte(collectorFixture(t, "catalog-collector-sets.html")), nil
			})
			steps, err := catalogrunner.Operations(t.Context(), api.db, api.store, pages, 0)
			require.NoError(t, err)
			var selected []catalogrunner.Step
			for _, step := range steps {
				if step.Name == "ingest-asia" || step.Name == "ingest-collector" || step.Name == "host-images" || step.Name == "host-assets" {
					selected = append(selected, step)
				}
			}
			worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), selected, "repair-test")
			handler = worker.Handler()
			api.store.EXPECT().Put(mock.Anything, mock.Anything, mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, key, _ string, _ []byte) error {
				if tc.mode == "cover-outage" && !recovered && strings.HasPrefix(key, "expansion-sets/") {
					return errors.New("private cover storage outage")
				}
				if tc.mode == "logo-outage" && !recovered && strings.HasPrefix(key, "expansion-set-logos/") {
					return errors.New("private logo storage outage")
				}
				if tc.mode == "storage" && !recovered && strings.HasPrefix(key, "cards/"+card.ID.String()+"/") {
					return errors.New("private storage outage")
				}
				return nil
			}).Maybe()
			var lastID uuid.UUID
			var completedNewImageRequests, completedRepairImageRequests int
			for i := 0; i < 2; i++ {
				run := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
				require.True(t, run.Admitted)
				lastID = run.Run.ID
				worker.Wait()
				if tc.mode == "comparison-outage" {
					failed := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected
					require.NotNil(t, failed.Attempt)
					assert.Nil(t, failed.Attempt.Steps[0].Outcomes.Sources[0].BlockedCreations, "a failed comparison does not prove that a source record would create a Card")
					return
				}
				if tc.mode == "collector-outage" {
					failed := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected
					require.NotNil(t, failed.Attempt)
					sources := failed.Attempt.Steps[0].Outcomes.Sources
					require.Len(t, sources, 2)
					assert.Equal(t, entity.SourcePokemonAsia, sources[0].Source)
					assert.Equal(t, "blocked", sources[0].Status, "successful discovery cannot complete a Source with unsaved creates")
					assert.Equal(t, "partially-failed", sources[1].Status)
					assert.Equal(t, 2, sources[0].DiscoveredRecords)
					assert.Equal(t, 1, sources[0].Processed)
					assert.Equal(t, 1, sources[0].MetadataChanges)
					assert.Equal(t, 1, sources[0].MetadataTakeovers)
					require.NotNil(t, sources[0].BlockedCreations)
					assert.Equal(t, 1, *sources[0].BlockedCreations)
					assert.Nil(t, sources[1].ListingSize, "failed listing has unknown size, not zero")
					assert.Nil(t, sources[1].BlockedCreations)
					assert.NotEmpty(t, sources[0].BlockedReason)
					assert.Equal(t, "list-source-records", sources[1].Failures[0].Operation)
					var count int64
					require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
					assert.Equal(t, int64(1), count, "incomplete discovery must keep creates blocked")
					return
				}
				if tc.failedDetail || tc.mode == "fallback-outage" || tc.mode == "storage" || tc.mode == "logo-outage" || tc.mode == "reused-outage" || tc.mode == "cover-outage" {
					failed := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected
					wantStep := "ingest-asia"
					if tc.mode == "logo-outage" {
						wantStep = "host-images"
					}
					assert.Equal(t, wantStep, failed.Step)
					if tc.failedDetail {
						require.NotNil(t, failed.Attempt)
						sources := failed.Attempt.Steps[0].Outcomes.Sources
						require.Len(t, sources, 2)
						assert.Equal(t, entity.SourcePokemonAsia, sources[0].Source)
						assert.Equal(t, "partially-failed", sources[0].Status)
						require.NotEmpty(t, sources[0].Failures)
						assert.Equal(t, "fetch-source-detail", sources[0].Failures[0].Operation)
						assert.Contains(t, ezutil.MapSlice(failed.Attempt.Steps[0].Failures, func(failure entity.CatalogFailureReport) string { return failure.Source + "/" + failure.Operation }), entity.SourcePokemonAsia+"/fetch-source-detail")
						assert.Equal(t, 3, sources[0].DiscoveredRecords)
						assert.Equal(t, 1, sources[0].Failed)
						assert.Equal(t, 1, sources[0].Processed)
						assert.Equal(t, 1, sources[0].MetadataChanges)
						assert.Equal(t, 1, sources[0].MetadataTakeovers)
						require.NotNil(t, sources[0].BlockedCreations)
						assert.Equal(t, 1, *sources[0].BlockedCreations)
						assert.Equal(t, 1, sources[1].Processed)
						assert.Equal(t, 1, sources[1].Unchanged)
						assert.NotContains(t, sources[0].Failures[0].Reason, "private")
						assert.Equal(t, entity.SourceTCGCollector, sources[1].Source)
						assert.Equal(t, "completed", sources[1].Status)
					}
					var hostedSeries int64
					require.NoError(t, api.db.Model(&entity.Series{}).Where("image_key <> ?", "").Count(&hostedSeries).Error)
					assert.Positive(t, hostedSeries, "production asset hosting must finish despite the earlier error")
					assert.Positive(t, failed.Outcomes.RetryableErrors)
					assert.Contains(t, failed.Error, "Partial failure")
					if tc.mode == "fallback-outage" {
						assert.Equal(t, 2, catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.Outcomes.ImageRepairs)
						assert.NotEmpty(t, api.cardRow(t, card.ID).ImageKey, "successful fallback must persist despite the Asia error")
					}
					require.Equal(t, "failed", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State)
					assert.Equal(t, entity.SourcePokemonAsia, api.cardRow(t, card.ID).UpdatedBy, "one failed detail must not discard safe repairs")
					evidence := sourceEvidence(t, api, c.bearerHeader, set.ID)
					if tc.mode == "storage" {
						assert.Positive(t, failed.Outcomes.HostingOnly)
						assert.Equal(t, card.ImageKey, api.cardRow(t, card.ID).ImageKey)
					}
					wantEvidence := 3
					if tc.failedDetail {
						wantEvidence = 4
					}
					if tc.mode == "reused-outage" {
						wantEvidence = 4
						assert.Positive(t, failed.Outcomes.PendingReview, "review holds must not hide network errors")
					}
					require.Len(t, evidence, wantEvidence, "successful observations must persist even when creation waits")
					for _, source := range evidence {
						if tc.mode == "reused-outage" && source.UpstreamID == "104" {
							assert.Equal(t, "number-reused-by-source", source.Reason)
							assert.Equal(t, "validated", source.ImageState)
							assert.Equal(t, "review", source.Work, "comparison failures must not bypass an identity review hold")
						}
						if source.UpstreamID == "101" && (tc.failedDetail || tc.mode == "cover-outage") {
							assert.Nil(t, source.CardID)
						}
					}
					var count int64
					require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
					if tc.failedDetail || tc.mode == "reused-outage" || tc.mode == "cover-outage" {
						assert.Equal(t, int64(1), count, "incomplete discovery must not authorize new identities")
					} else {
						assert.Equal(t, int64(2), count, "storage failure must not stop safe new Card ingestion")
					}
					mu.Lock()
					assert.Equal(t, 1, requests["collector-list"], "a failed source must not discard the other source pass")
					details := requests["/id/card-search/detail/102/?"]
					mu.Unlock()
					editedCardID := card.ID
					if tc.mode == "storage" {
						for _, source := range evidence {
							if source.Source == entity.SourcePokemonAsia && source.UpstreamID == "101" {
								require.NotNil(t, source.CardID)
								editedCardID = *source.CardID
							}
						}
					}
					edit := c.editBody("Admin after failure", "Pokémon")
					edit["rarityId"] = api.cardRow(t, editedCardID).RarityID.String()
					require.Equal(t, http.StatusOK, api.Put("/admin/cards/"+editedCardID.String(), c.bearerHeader, edit).Code)
					recovered = true
					if tc.mode == "fallback-outage" {
						tc.mode = ""
					}
					restarted := startCatalogRun(t, api, c.bearerHeader, fmt.Sprintf("/admin/catalog-runs/%s/retry", run.Run.ID))
					require.True(t, restarted.Admitted)
					assert.Equal(t, run.Run.ID, restarted.Run.ID)
					worker.Wait()
					assert.Equal(t, "success", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State)
					assert.Equal(t, "Admin after failure", api.cardRow(t, editedCardID).Name)
					if tc.failedDetail {
						previous := catalogView(t, api, c.bearerHeader, run.Run.ID, 1).Selected.Attempt
						require.NotNil(t, previous)
						assert.Equal(t, 1, previous.Steps[0].Outcomes.Sources[0].Failed)
						assert.Equal(t, 3, previous.Steps[0].Outcomes.Sources[0].DiscoveredRecords)
						latest := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.Attempt
						require.NotNil(t, latest)
						assert.Zero(t, latest.Steps[0].Outcomes.Sources[0].Failed)
						assert.Nil(t, previous.Recovery)
						require.NotNil(t, latest.Recovery)
						assert.Equal(t, 1, latest.Recovery.ComparedTo)
						require.Len(t, latest.Recovery.Recovered, 1)
						cleared := latest.Recovery.Recovered[0]
						assert.Equal(t, entity.CatalogIngest, cleared.Step)
						assert.Equal(t, entity.SourcePokemonAsia, cleared.Source)
						assert.Equal(t, "fetch-source-detail", cleared.Operation)
						assert.Equal(t, []string{"103"}, cleared.Identifiers)
						assert.Empty(t, latest.Recovery.Unresolved)
						var recoveredSource entity.CardSourceRecord
						require.NoError(t, api.db.Where("source = ? AND upstream_id = ?", entity.SourcePokemonAsia, "103").First(&recoveredSource).Error)
						assert.NotNil(t, recoveredSource.CardID, "an omitted source ID must retry from saved discovery")
					}
					if tc.mode == "reused-outage" {
						for _, source := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
							if source.UpstreamID == "104" {
								assert.Equal(t, "review", source.Work, "successful comparison leaves only the Admin review")
								assert.Equal(t, "number-reused-by-source", source.Reason)
							}
						}
					}
					if tc.mode == "storage" {
						for _, source := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
							if source.Source == entity.SourcePokemonAsia && source.UpstreamID == "102" {
								assert.Equal(t, "hosted", source.ImageState)
							}
						}
					}
					mu.Lock()
					if tc.mode == "storage" || tc.failedDetail {
						assert.Equal(t, details, requests["/id/card-search/detail/102/?"], "saved validation retries hosting without source detail ingestion")
					}
					mu.Unlock()
					return
				}
				require.Equal(t, "success", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State)
				response := api.Get("/admin/catalog-runs?run="+run.Run.ID.String(), c.bearerHeader)
				require.Contains(t, response.Body.String(), `"outcomes":`, "Admin must see saved ingestion outcomes")
				outcomes := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.Outcomes
				if i == 0 {
					wantCreates := 1
					if !tc.workingImage {
						wantCreates++
					}
					if tc.mode == "review" {
						wantCreates--
					}
					assert.Equal(t, wantCreates, outcomes.NewCards)
					wantTakeovers := 1
					if tc.mode == "admin" || tc.mode == "hosting" || tc.mode == "asia-missing" {
						wantTakeovers = 0
					}
					assert.Equal(t, wantTakeovers, outcomes.MetadataTakeovers)
					if tc.mode == "hosting" {
						assert.Equal(t, 2, outcomes.ImageRepairs)
					}
				} else {
					assert.Zero(t, outcomes.NewCards)
					assert.Zero(t, outcomes.MetadataTakeovers)
					if tc.mode == "fallback" {
						assert.Zero(t, outcomes.ImageRepairs, "retaining a hosted fallback is not another repair")
					}
					assert.Positive(t, outcomes.Skipped)
				}
				if tc.mode == "review" {
					assert.Equal(t, 1, outcomes.PendingReview)
					reports := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.Attempt.Steps[0].Outcomes.Sources
					assert.Equal(t, 1, reports[0].PendingReview)
					assert.Equal(t, 2, reports[0].Processed)
					assert.Zero(t, reports[0].Failed)
					assert.Equal(t, "completed-with-warnings", reports[0].Status)
				}
				assert.NotContains(t, response.Body.String(), "unused-fixture-key")
				assert.NotContains(t, response.Body.String(), "raw")
				assert.NotContains(t, response.Body.String(), "holdings")
				mu.Lock()
				if i == 0 {
					completedNewImageRequests = requests["/fixture/asia-101?"]
					completedRepairImageRequests = requests["/fixture/asia-102?"]
				} else {
					assert.Equal(t, completedNewImageRequests, requests["/fixture/asia-101?"], "Final images need no repeat requests")
				}
				mu.Unlock()
				repaired := api.cardRow(t, card.ID)
				assert.Equal(t, entity.SourceTCGCollector, repaired.CreatedBy)
				if tc.mode == "admin" {
					assert.Equal(t, entity.SourceAdmin, repaired.UpdatedBy)
					assert.Equal(t, card.Name, repaired.Name)
				} else {
					assert.Equal(t, entity.SourcePokemonAsia, repaired.UpdatedBy)
					assert.Equal(t, "Official Asia Card", repaired.Name)
				}
				if (tc.mode == "fallback" || tc.mode == "asia-missing") && tc.workingImage {
					assert.Equal(t, card.ImageKey, repaired.ImageKey)
				}
				if tc.mode == "fallback" && !tc.workingImage {
					assert.NotEmpty(t, repaired.ImageKey)
				}
				var count int64
				require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
				wantCards := int64(2)
				if !tc.workingImage {
					wantCards = 3
				}
				if tc.mode == "review" {
					wantCards--
				}
				assert.Equal(t, wantCards, count)
				for _, source := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
					if source.Source == entity.SourcePokemonAsia && source.UpstreamID == "102" {
						require.NotNil(t, source.CardID)
						assert.Equal(t, card.ID, *source.CardID)
					}
				}
			}
			// Both saved source checkpoints enter the production combined flow.
			for _, checkpoint := range []string{"ingest-asia", "ingest-collector"} {
				require.NoError(t, api.db.Model(&entity.CatalogRun{}).Where("id = ?", lastID).Updates(map[string]any{"state": "failed", "step": checkpoint}).Error)
				restarted := startCatalogRun(t, api, c.bearerHeader, fmt.Sprintf("/admin/catalog-runs/%s/retry", lastID))
				require.True(t, restarted.Admitted)
				assert.Equal(t, lastID, restarted.Run.ID)
				worker.Wait()
				require.Equal(t, "success", catalogView(t, api, c.bearerHeader, lastID).Selected.State)
			}
			require.NoError(t, api.db.First(&set, "id = ?", set.ID).Error)
			assert.True(t, set.Published)
			assert.Equal(t, entity.SourceTCGCollector, set.CreatedBy)
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, 4, requests["collector-list"], "each run must read a fresh Collector listing once")
			assert.Equal(t, 4, requests["collector-sets"])
			wantNewDetails, wantRepairDetails := 1, 1
			if tc.mode == "review" {
				wantNewDetails = 0
			}
			if tc.mode == "hosting" {
				wantRepairDetails = 0
			}
			if tc.mode == "fallback" || tc.mode == "asia-missing" {
				wantRepairDetails = 4
			}
			assert.Equal(t, wantNewDetails, requests["/id/card-search/detail/101/?"])
			assert.Equal(t, wantRepairDetails, requests["/id/card-search/detail/102/?"])
			assert.Equal(t, completedNewImageRequests, requests["/fixture/asia-101?"], "saved source checkpoints must also skip Final images")
			if tc.mode == "" || tc.mode == "hosting" || tc.mode == "review" {
				assert.Positive(t, completedRepairImageRequests)
				assert.Equal(t, completedRepairImageRequests, requests["/fixture/asia-102?"], "Final images must not repeat on later runs")
				if tc.workingImage {
					assert.Equal(t, 1, completedRepairImageRequests, "hosting-only work needs one image fetch")
				}
			}
			for request, count := range requests {
				if strings.Contains(request, "pageNo=") {
					wantPasses := 4
					if strings.Contains(request, "rarity%5B%5D=") && tc.mode != "fallback" && tc.mode != "asia-missing" {
						wantPasses = 1
					}
					assert.Equal(t, wantPasses, count, "general discovery repeats each run; rarity sweeps need unfinished detail work: %s", request)
				}
			}
		})
	}
}

func TestCatalogSourceStatusTracksUnfinishedRecords(t *testing.T) {
	for _, tc := range []struct {
		name           string
		cancel         bool
		failedRepair   int
		failedCreate   bool
		fatalDiscovery bool
		want           []string
	}{
		{name: "completed assessment knows zero", want: []string{"completed", "completed"}},
		{name: "fatal discovery keeps earlier groups", fatalDiscovery: true, want: []string{"failed", "not-started"}},
		{name: "cancel after discovery", cancel: true, want: []string{"interrupted", "interrupted"}},
		{name: "first repair fails", failedRepair: 1, want: []string{"partially-failed", "blocked"}},
		{name: "finished Source survives later repair failure", failedRepair: 2, want: []string{"completed", "partially-failed"}},
		{name: "deferred create fails", failedCreate: true, want: []string{"partially-failed", "blocked"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const secret = "source-progress-test"
			var handler http.Handler
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
			defer server.Close()
			api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
			c := api.seedAdminCatalog(t)
			requests := []dto.IngestCardRequest{
				{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "First Source Card", Category: "Pokémon"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "source-first", Number: "001"}},
				{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Second Source Card", Category: "Pokémon"}, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "source-second", Number: "002"}},
			}
			if tc.failedRepair == 2 {
				card := seedCatalogCard(t, api, c, "001", "hosted-first")
				require.NoError(t, api.db.Model(&card).Update("image_version", "v1").Error)
				require.NoError(t, api.db.Create(&entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: "source-first", ExpansionSetID: c.set.ID, Number: "001", CardID: &card.ID, AcceptedExpansionSetID: &c.set.ID, AcceptedNumber: "001", ImageState: "hosted", ValidatedImageVersion: "v1", HostedImageVersion: "v1", HostedImageKey: card.ImageKey}).Error)
			}
			if tc.failedRepair > 0 {
				requests[tc.failedRepair-1].Card.ExpansionSetID = uuid.New()
			}
			if tc.failedCreate {
				require.NoError(t, api.db.Callback().Create().Before("gorm:create").Register("fail-deferred-card", func(db *gorm.DB) {
					if db.Statement.Table == "cards" {
						db.Error = errors.New("simulated Card insert failure")
					}
				}))
				defer func() { require.NoError(t, api.db.Callback().Create().Remove("fail-deferred-card")) }()
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			sources := ezutil.MapSlice(requests, func(req dto.IngestCardRequest) service.CardDiscoverySource {
				return service.CardDiscoverySource{Source: req.Observation.Source, Discover: func(ctx context.Context, writer service.CardIngestionService) error {
					_, err := writer.Save(ctx, req)
					if tc.fatalDiscovery {
						service.ReportCardDiscovery(writer, dto.CardDiscoveryEvent{Source: req.Observation.Source, Operation: "fetch-source-detail", Failed: true, RecordID: "safe-id"})
						return context.DeadlineExceeded
					}
					if tc.cancel && req.Observation.Source == entity.SourceTCGCollector {
						cancel()
					}
					return err
				}}
			})
			cardRepo := repository.NewCardRepository(crud.NewRepository[entity.Card](api.db))
			sourceRepo := repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))
			images := service.NewCatalogImageService(crud.NewTransactor(api.db), cardRepo, pokemonasia.NewIngester(api.db, api.store, 0), sourceRepo)
			ingestion := service.NewCardIngestionRunService(resolutionIngester(api), sources, images)
			worker := catalogrunner.NewWorker(ctx, repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: entity.CatalogIngest, Ingest: ingestion.RepairFirst}}, secret)
			defer worker.Wait()
			handler = worker.Handler()
			admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
			worker.Wait()
			saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
			require.NotNil(t, saved)
			reports := saved.Steps[0].Outcomes.Sources
			require.Len(t, reports, 2)
			for i := range reports {
				assert.Equal(t, tc.want[i], reports[i].Status, reports[i].Source)
				if tc.cancel || tc.failedRepair > 0 || tc.fatalDiscovery {
					assert.Nil(t, reports[i].BlockedCreations, "unassessed creates must stay unknown")
				} else {
					require.NotNil(t, reports[i].BlockedCreations)
					assert.Zero(t, *reports[i].BlockedCreations)
				}
			}
			if tc.fatalDiscovery {
				require.Len(t, reports[0].Failures, 2)
				assert.Equal(t, "discover-source", reports[0].Failures[1].Operation)
				assert.Equal(t, "timeout", reports[0].Failures[1].Code)
				assert.Len(t, saved.Steps[0].Failures, 2, "Source errors must not get duplicate step groups")
			}
		})
	}
}

func TestCatalogWorkerDiscoversNewCollectorSet(t *testing.T) {
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "new-set-test"})
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"001/100"}, "v1"))
	body := readinessPNG(t, 80)
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/fixture/") {
			_, err := w.Write(body)
			assert.NoError(t, err)
		}
	})
	transport := http.DefaultTransport.(*http.Transport)
	dial := transport.DialContext
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr == server.Listener.Addr().String() {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		return dial(ctx, network, addr)
	}
	oldClient := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: http.DefaultTransport}
	t.Cleanup(func() { http.DefaultClient = oldClient })
	previous := config.Global
	config.Global = &config.Config{Gemini: config.Gemini{APIKey: "unused-fixture-key"}}
	t.Cleanup(func() { config.Global = previous })
	api.store.EXPECT().Put(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	steps, err := catalogrunner.Operations(t.Context(), api.db, api.store, tcgcollector.NewDirSource(dir), 0)
	require.NoError(t, err)
	var selected []catalogrunner.Step
	for _, step := range steps {
		if step.Name == "ingest-asia" || step.Name == "ingest-collector" {
			selected = append(selected, step)
		}
	}
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), selected, "new-set-test")
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.True(t, admitted.Admitted)
	worker.Wait()
	view := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected
	require.NotNil(t, view.Attempt)
	reports := view.Attempt.Steps[0].Outcomes.Sources
	require.Len(t, reports, 2)
	require.NotNil(t, reports[0].ExpansionSets)
	assert.Zero(t, *reports[0].ExpansionSets)
	require.NotNil(t, reports[0].ListingSize)
	assert.Zero(t, *reports[0].ListingSize, "a successful empty listing has a known zero size")
	assert.Equal(t, 1, reports[1].DiscoveredRecords)
	assert.Equal(t, 1, reports[1].Processed)
	assert.Equal(t, 1, reports[1].NewCards)
	assert.Zero(t, reports[1].MetadataChanges)
	assert.Zero(t, reports[1].Failed)
	require.Equal(t, "success", view.State, view.Error)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	sources := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, sources, 1)
	assert.NotNil(t, sources[0].CardID)
}

func TestCatalogManualComparisonKeepsSourceScope(t *testing.T) {
	for _, source := range []string{entity.SourcePokemonAsia, entity.SourceTCGCollector} {
		for _, state := range []string{"unknown", "hosted"} {
			t.Run(source+"/"+state, func(t *testing.T) {
				api := catalogTestAPI(t)
				c := api.seedAdminCatalog(t)
				dir := prepareCollectorFixture(t, api)
				collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"001/100"}, "v1"))
				var game entity.Game
				require.NoError(t, api.db.Where("slug = ?", "pokemon-tcg").First(&game).Error)
				set := entity.ExpansionSet{GameID: game.ID, LocaleID: c.set.LocaleID, Code: "AS4D", Name: "Comparison set", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
				require.NoError(t, api.db.Create(&set).Error)
				body := readinessPNG(t, 80)
				version := fmt.Sprintf("%x", sha256.Sum256(body))
				otherSource, otherNumber := entity.SourceTCGCollector, "001"
				otherURL, allowedHost, incomingID := "https://static.tcgcollector.com/fixture/candidate", "asia.pokemon-card.com", "101"
				if source == entity.SourceTCGCollector {
					otherSource, otherNumber = entity.SourcePokemonAsia, "DAR"
					otherURL, allowedHost, incomingID = "https://asia.pokemon-card.com/fixture/candidate", "static.tcgcollector.com", "1"
				}
				card := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: otherNumber, Name: "Existing energy", Category: "Energi", CreatedBy: otherSource, UpdatedBy: otherSource, SourceImageURL: otherURL, ImageKey: "kept-image", ImageVersion: version}
				require.NoError(t, api.db.Create(&card).Error)
				record := entity.CardSourceRecord{Source: otherSource, UpstreamID: "existing", ExpansionSetID: set.ID, Number: otherNumber, CardID: &card.ID, AcceptedExpansionSetID: &set.ID, AcceptedNumber: otherNumber, ImageURL: card.SourceImageURL, ImageState: state}
				if state == "hosted" {
					record.ValidatedImageVersion, record.HostedImageVersion, record.HostedImageKey = version, version, card.ImageKey
					api.store.EXPECT().Get(mock.Anything, card.ImageKey).Return(body, nil).Once()
				}
				require.NoError(t, api.db.Create(&record).Error)
				var outsideScope atomic.Int32
				readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
					if r.Host != allowedHost {
						outsideScope.Add(1)
					}
					response := ""
					switch {
					case strings.HasPrefix(r.URL.Path, "/fixture/"):
						_, err := w.Write(body)
						assert.NoError(t, err)
						return
					case strings.Contains(r.URL.Path, "/detail/"):
						response = strings.ReplaceAll(collectorFixture(t, "catalog-asia-card.html"), "001/100", "DAR")
						response = strings.ReplaceAll(response, "https://asia.pokemon-card.com/fixture/asia-101", "/fixture/asia-101")
					case r.URL.Query().Get("pageNo") == "1" && strings.Contains(r.URL.Path, "/list/"):
						response = collectorFixture(t, "catalog-asia-list.html")
					case r.URL.Query().Get("pageNo") == "1":
						response = collectorFixture(t, "catalog-asia-expansions.html")
					}
					_, err := w.Write([]byte(response))
					assert.NoError(t, err)
				})
				oldClient := http.DefaultClient
				http.DefaultClient = &http.Client{Transport: http.DefaultTransport}
				t.Cleanup(func() { http.DefaultClient = oldClient })
				if source == entity.SourcePokemonAsia {
					summary, err := pokemonasia.NewIngester(api.db, api.store, 0).Run(t.Context(), "", "AS4D")
					require.NoError(t, err)
					require.Empty(t, summary.Failures)
				} else {
					report, err := tcgcollector.NewIngester(api.db, api.store, tcgcollector.NewDirSource(dir)).Run(t.Context(), tcgcollector.Options{Apply: true, SetCode: "AS4D"})
					require.NoError(t, err)
					sf, cf := report.Failures()
					require.Zero(t, sf+cf, "%+v", report)
				}
				assert.Zero(t, outsideScope.Load(), "manual comparison must not fetch another source's images")
				var observed entity.CardSourceRecord
				require.NoError(t, api.db.Where("source = ? AND upstream_id = ?", source, incomingID).First(&observed).Error)
				assert.Nil(t, observed.CardID)
				if state == "unknown" {
					assert.Equal(t, "comparison-image-unavailable", observed.Reason)
				} else {
					assert.Equal(t, "likely-duplicate", observed.Reason)
					assert.NotEmpty(t, observed.Candidates)
				}
				var count int64
				require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
				assert.Equal(t, int64(1), count)
				assert.Equal(t, card.ImageKey, api.cardRow(t, card.ID).ImageKey)
			})
		}
	}
}

func TestCatalogManualSourceRunsKeepTheirScope(t *testing.T) {
	for _, source := range []string{entity.SourcePokemonAsia, entity.SourceTCGCollector} {
		t.Run(source, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			prepareCollectorFixture(t, api)
			var game entity.Game
			require.NoError(t, api.db.Where("slug = ?", "pokemon-tcg").First(&game).Error)
			set := entity.ExpansionSet{GameID: game.ID, LocaleID: c.set.LocaleID, Code: "AS4D", Name: "Protected set", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceAdmin, Published: false}
			require.NoError(t, api.db.Create(&set).Error)
			require.NoError(t, api.db.Model(&set).Update("published", false).Error)
			card := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Admin Card", Category: "Pokémon", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceAdmin, ImageKey: "working-collector", SourceImageURL: "https://static.tcgcollector.com/fixture/collector-image-v1"}
			if source == entity.SourcePokemonAsia {
				card.UpdatedBy = entity.SourcePokemonAsia
			}
			require.NoError(t, api.db.Create(&card).Error)
			for _, record := range []entity.CardSourceRecord{
				{Source: entity.SourcePokemonAsia, UpstreamID: "101", ImageURL: "https://asia.pokemon-card.com/fixture/asia-101"},
				{Source: entity.SourceTCGCollector, UpstreamID: "1", ImageURL: card.SourceImageURL},
			} {
				record.ExpansionSetID, record.Number, record.CardID = set.ID, "001/100", &card.ID
				record.AcceptedExpansionSetID, record.AcceptedNumber = &set.ID, record.Number
				require.NoError(t, api.db.Create(&record).Error)
			}
			var requests, details, imageRequests atomic.Int32
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				assert.Equal(t, entity.SourcePokemonAsia, source, "Collector-only runs must not invoke Asia")
				assert.Equal(t, "asia.pokemon-card.com", r.Host, "Asia-only runs must not use Collector image fallback")
				requests.Add(1)
				if strings.HasPrefix(r.URL.Path, "/fixture/") {
					imageRequests.Add(1)
					w.WriteHeader(http.StatusNotFound)
					return
				}
				body := ""
				switch {
				case strings.Contains(r.URL.Path, "/detail/"):
					details.Add(1)
					body = collectorFixture(t, "catalog-asia-card.html")
				case r.URL.Query().Get("pageNo") == "1" && strings.Contains(r.URL.Path, "/list/"):
					body = collectorFixture(t, "catalog-asia-list.html")
				case r.URL.Query().Get("pageNo") == "1":
					body = collectorFixture(t, "catalog-asia-expansions.html")
				}
				_, err := w.Write([]byte(body))
				assert.NoError(t, err)
			})
			if source == entity.SourcePokemonAsia {
				oldClient := http.DefaultClient
				http.DefaultClient = &http.Client{Transport: http.DefaultTransport}
				t.Cleanup(func() { http.DefaultClient = oldClient })
				in := pokemonasia.NewIngester(api.db, api.store, 0)
				for _, code := range []string{"NO-SUCH-SET", "AS4D"} {
					summary, err := in.Run(t.Context(), "", code)
					require.NoError(t, err)
					require.Empty(t, summary.Failures)
				}
				assert.Positive(t, requests.Load())
				assert.Equal(t, int32(1), details.Load(), "the matching set must reach source-detail ingestion")
				assert.Positive(t, imageRequests.Load(), "the matching Card must reach source-limited image work")
			} else {
				pages := mocks.NewMockPageSource(t)
				pages.EXPECT().Fetch(mock.Anything, "https://www.tcgcollector.com/sets/id").Return([]byte(collectorFixture(t, "catalog-collector-sets.html")), nil)
				pages.EXPECT().Fetch(mock.Anything, "https://www.tcgcollector.com/sets/1/fixture").Return([]byte(collectorFixtureList(t, []string{"001/100"}, "v1")), nil)
				in := tcgcollector.NewIngester(api.db, api.store, pages)
				for _, options := range []tcgcollector.Options{{SetCode: "NO-SUCH-SET", Apply: true}, {SetCode: "AS4D"}, {SetCode: "AS4D", Apply: true}} {
					report, err := in.Run(t.Context(), options)
					if options.SetCode == "NO-SUCH-SET" {
						require.Error(t, err)
						continue
					}
					require.NoError(t, err)
					sf, cf := report.Failures()
					require.Zero(t, sf+cf)
				}
				assert.Zero(t, requests.Load())
			}
			after := api.cardRow(t, card.ID)
			assert.Equal(t, card.Name, after.Name)
			assert.Equal(t, card.LocalID, after.LocalID)
			assert.Equal(t, card.CreatedBy, after.CreatedBy)
			assert.Equal(t, card.UpdatedBy, after.UpdatedBy)
			assert.Equal(t, card.ImageKey, after.ImageKey)
			var savedSet entity.ExpansionSet
			require.NoError(t, api.db.First(&savedSet, "id = ?", set.ID).Error)
			assert.Equal(t, set.Name, savedSet.Name)
			assert.False(t, savedSet.Published)
			var count int64
			require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
			assert.Equal(t, int64(1), count)
		})
	}
}
