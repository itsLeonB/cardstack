package routes

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogWorkerSharesDiscoveryAndRepairsBeforeCreates(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		workingImage, failedDetail bool
	}{
		{"working Collector fallback", true, false},
		{"missing Collector image", false, false},
		{"partial discovery keeps repairs", true, true},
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
			set := entity.ExpansionSet{GameID: game.ID, LocaleID: c.set.LocaleID, Code: "AS4D", Name: "Collector set", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector, Published: true}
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
			require.NoError(t, api.db.Create(&card).Error)
			record := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "1", ExpansionSetID: set.ID, Number: "002/100", CardID: &card.ID, AcceptedExpansionSetID: &set.ID, AcceptedNumber: "002/100", ImageURL: card.SourceImageURL, ImageState: "hosted", ValidatedImageVersion: version, HostedImageVersion: version, HostedImageKey: card.ImageKey}
			if !tc.workingImage {
				record.ImageState, record.ValidatedImageVersion, record.HostedImageVersion = "missing", "", ""
			}
			require.NoError(t, api.db.Create(&record).Error)
			previous := config.Global
			config.Global = &config.Config{Gemini: config.Gemini{APIKey: "unused-fixture-key"}}
			t.Cleanup(func() { config.Global = previous })

			api.store.EXPECT().Get(mock.Anything, "working-fallback").Return(body, nil).Maybe()
			var mu sync.Mutex
			requests := map[string]int{}
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				requests[r.URL.Path+"?"+r.URL.RawQuery]++
				mu.Unlock()
				response := ""
				switch {
				case strings.HasPrefix(r.URL.Path, "/fixture/"):
					if r.URL.Path == "/fixture/asia-102" {
						var count int64
						assert.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
						assert.Equal(t, int64(1), count, "repair image work must precede new Card insertion")
					}
					image := body
					if r.URL.Path == "/fixture/asia-101" || r.URL.Path == "/fixture/asia-104" {
						image = newBody
					}
					_, err := w.Write(image)
					assert.NoError(t, err)
					return
				case strings.Contains(r.URL.Path, "/detail/"):
					if strings.Contains(r.URL.Path, "/103/") {
						w.WriteHeader(http.StatusNotFound)
						return
					}
					response = collectorFixture(t, "catalog-asia-card.html")
					if strings.Contains(r.URL.Path, "/104/") {
						response = strings.ReplaceAll(strings.ReplaceAll(response, "001/100", "004/100"), "asia-101", "asia-104")
					}
					if strings.Contains(r.URL.Path, "/102/") {
						response = strings.ReplaceAll(strings.ReplaceAll(response, "001/100", "002/100"), "asia-101", "asia-102")
					}
				case strings.Contains(r.URL.Path, "/list/") && r.URL.Query().Get("pageNo") == "1":
					first := collectorFixture(t, "catalog-asia-list.html")
					response = first + strings.ReplaceAll(first, "/101/", "/102/")
					if !tc.workingImage {
						response += strings.ReplaceAll(first, "/101/", "/104/")
					}
					if tc.failedDetail {
						response += strings.ReplaceAll(first, "/101/", "/103/")
					}
				case r.URL.Query().Get("pageNo") == "1":
					response = collectorFixture(t, "catalog-asia-expansions.html")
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
					listing := collectorFixtureList(t, []string{"002/100"}, "v1")
					if !tc.workingImage {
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
			steps, err := catalogrunner.Operations(t.Context(), api.db, api.store, pages)
			require.NoError(t, err)
			var selected []catalogrunner.Step
			for _, step := range steps {
				if step.Name == "ingest-asia" || step.Name == "ingest-collector" || step.Name == "host-images" {
					selected = append(selected, step)
				}
			}
			worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), selected, "repair-test")
			handler = worker.Handler()
			api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", mock.Anything).Return(nil).Maybe()
			var lastID uuid.UUID
			for i := 0; i < 2; i++ {
				run := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
				require.True(t, run.Admitted)
				lastID = run.Run.ID
				worker.Wait()
				if tc.failedDetail {
					require.Equal(t, "failed", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State)
					assert.Equal(t, entity.SourcePokemonAsia, api.cardRow(t, card.ID).UpdatedBy, "one failed detail must not discard safe repairs")
					evidence := sourceEvidence(t, api, c.bearerHeader, set.ID)
					require.Len(t, evidence, 3, "successful observations must persist even when creation waits")
					for _, source := range evidence {
						if source.UpstreamID == "101" {
							assert.Nil(t, source.CardID)
						}
					}
					var count int64
					require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
					assert.Equal(t, int64(1), count, "incomplete discovery must not authorize new identities")
					mu.Lock()
					defer mu.Unlock()
					assert.Equal(t, 1, requests["collector-list"], "a failed source must not discard the other source pass")
					return
				}
				require.Equal(t, "success", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State)
				repaired := api.cardRow(t, card.ID)
				assert.Equal(t, entity.SourceTCGCollector, repaired.CreatedBy)
				assert.Equal(t, entity.SourcePokemonAsia, repaired.UpdatedBy)
				assert.Equal(t, "Official Asia Card", repaired.Name)
				var count int64
				require.NoError(t, api.db.Model(&entity.Card{}).Where("expansion_set_id = ?", set.ID).Count(&count).Error)
				wantCards := int64(2)
				if !tc.workingImage {
					wantCards = 3
				}
				assert.Equal(t, wantCards, count)
				for _, source := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
					if source.Source == entity.SourcePokemonAsia && source.UpstreamID == "102" {
						require.NotNil(t, source.CardID)
						assert.Equal(t, card.ID, *source.CardID)
					}
				}
			}
			// A saved checkpoint from the old two-source runner must enter the combined flow.
			require.NoError(t, api.db.Model(&entity.CatalogRun{}).Where("id = ?", lastID).Updates(map[string]any{"state": "failed", "step": "ingest-collector"}).Error)
			restarted := startCatalogRun(t, api, c.bearerHeader, fmt.Sprintf("/admin/catalog-runs/%s/retry", lastID))
			require.True(t, restarted.Admitted)
			worker.Wait()
			require.Equal(t, "success", catalogView(t, api, c.bearerHeader, lastID).Selected.State)
			require.NoError(t, api.db.First(&set, "id = ?", set.ID).Error)
			assert.True(t, set.Published)
			assert.Equal(t, entity.SourceTCGCollector, set.CreatedBy)
			mu.Lock()
			defer mu.Unlock()
			assert.Equal(t, 3, requests["collector-list"], "each run must read a fresh Collector listing once")
			assert.Equal(t, 3, requests["collector-sets"])
			assert.Equal(t, 1, requests["/id/card-search/detail/101/?"])
			assert.Equal(t, 1, requests["/id/card-search/detail/102/?"])
			for request, count := range requests {
				if strings.Contains(request, "pageNo=") {
					assert.Equal(t, 3, count, fmt.Sprintf("one shared listing pass per run: %s", request))
				}
			}
		})
	}
}
