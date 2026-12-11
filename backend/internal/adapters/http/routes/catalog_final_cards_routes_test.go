package routes

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

func TestCatalogWorkerSkipsFinalAndRetriesHostingWithoutDetails(t *testing.T) {
	var handler http.Handler
	workerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer workerServer.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: workerServer.URL, Token: "final-test"})
	c := api.seedAdminCatalog(t)
	dir := prepareCollectorFixture(t, api)
	collectorFixtureFile(t, dir, "sets-1-fixture.html", strings.ReplaceAll(strings.ReplaceAll(collectorFixtureList(t, []string{"001/100"}, "v1"), "/cards/1/", "/cards/99/"), `data-card-id="1"`, `data-card-id="99"`))
	detail, err := os.ReadFile(filepath.Join(dir, "cards-1-fixture.html"))
	require.NoError(t, err)
	collectorFixtureFile(t, dir, "cards-99-fixture.html", string(detail))
	previous := config.Global
	config.Global = &config.Config{Gemini: config.Gemini{APIKey: "unused-fixture-key"}}
	t.Cleanup(func() { config.Global = previous })

	body := readinessPNG(t, 80)
	changedCollectorBody := readinessPNG(t, 120)
	var mu sync.Mutex
	requests := map[string]int{}
	numbers := map[string]string{"101": "001/100"}
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		requests[r.URL.Path]++
		var response string
		switch {
		case strings.HasPrefix(r.URL.Path, "/fixture/"):
			if r.URL.Path == "/fixture/legacy-missing" {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			content := body
			if r.URL.Path == "/fixture/collector-image-v3" {
				content = changedCollectorBody
			}
			_, err := w.Write(content)
			assert.NoError(t, err)
			return
		case strings.Contains(r.URL.Path, "/detail/"):
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/id/card-search/detail/"), "/")
			response = strings.ReplaceAll(collectorFixture(t, "catalog-asia-card.html"), "001/100", numbers[id])
			response = strings.ReplaceAll(response, "asia-101", "asia-"+id)
		case r.URL.Query().Get("pageNo") == "1" && strings.Contains(r.URL.Path, "/list/"):
			for id := range numbers {
				response += strings.ReplaceAll(collectorFixture(t, "catalog-asia-list.html"), "/101/", "/"+id+"/")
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
		if addr == workerServer.Listener.Addr().String() {
			return (&net.Dialer{}).DialContext(ctx, network, addr)
		}
		return dial(ctx, network, addr)
	}
	// Both source pages and image downloads use the controlled transport.
	oldClient := http.DefaultClient
	http.DefaultClient = &http.Client{Transport: http.DefaultTransport}
	t.Cleanup(func() { http.DefaultClient = oldClient })
	steps, err := catalogrunner.Operations(t.Context(), api.db, api.store, tcgcollector.NewDirSource(dir), 0)
	require.NoError(t, err)
	var selected []catalogrunner.Step
	for _, step := range steps {
		if step.Name == "ingest-asia" || step.Name == "host-images" {
			selected = append(selected, step)
		}
	}
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), selected, "final-test")
	handler = worker.Handler()
	run := func(path string) dto.CatalogRunAdmission {
		admitted := startCatalogRun(t, api, c.bearerHeader, path)
		require.True(t, admitted.Admitted)
		worker.Wait()
		return admitted
	}
	count := func(path string) int {
		mu.Lock()
		defer mu.Unlock()
		return requests[path]
	}

	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(assert.AnError).Twice()
	first := run("/admin/catalog-runs")
	require.Equal(t, "failed", catalogView(t, api, c.bearerHeader, first.Run.ID).Selected.State)
	var set entity.ExpansionSet
	require.NoError(t, api.db.Where("code = ?", "AS4D").First(&set).Error)
	evidence := sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.Len(t, evidence, 2)
	require.Equal(t, "validated", evidence[0].ImageState)
	detailsBefore := count("/id/card-search/detail/101/")
	require.NoError(t, api.db.Model(&set).Update("source_logo_url", "https://static.tcgcollector.com/fixture/logo").Error)
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Twice()
	second := run(fmt.Sprintf("/admin/catalog-runs/%s/retry", first.Run.ID))
	require.Equal(t, "success", catalogView(t, api, c.bearerHeader, second.Run.ID).Selected.State)
	assert.Equal(t, detailsBefore, count("/id/card-search/detail/101/"), "hosting retries must not fetch source metadata")
	evidence = sourceEvidence(t, api, c.bearerHeader, set.ID)
	require.True(t, evidence[0].Final)
	require.NoError(t, api.db.First(&set, "id = ?", set.ID).Error)
	assert.NotEmpty(t, set.LogoKey, "Final Card filtering must not drop set-logo hosting")
	imagesBefore := count("/fixture/asia-101")

	// Legacy keys are not receipts. Retryable records and review-only records can have no Card.
	legacy := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: "002", Name: "Legacy", Category: "Pokémon", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia, ImageKey: "legacy-key", Raw: "legacy raw"}
	require.NoError(t, api.db.Create(&legacy).Error)
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	for _, item := range []struct {
		id, number string
		review     bool
	}{{"103", "003/100", false}, {"104", "004/100", true}} {
		result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: set.ID, LocalID: strings.Split(item.number, "/")[0], Name: "Unfinished"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: item.id, Number: item.number, ReusedNumber: item.review}})
		require.NoError(t, err)
		require.Equal(t, "held", result.State)
	}
	mu.Lock()
	numbers["102"], numbers["103"], numbers["104"] = "002/100", "003/100", "004/100"
	mu.Unlock()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Twice()
	third := run("/admin/catalog-runs")
	require.Equal(t, "success", catalogView(t, api, c.bearerHeader, third.Run.ID).Selected.State)
	assert.Equal(t, detailsBefore, count("/id/card-search/detail/101/"))
	assert.Equal(t, imagesBefore, count("/fixture/asia-101"), "Final images receive no freshness requests")
	assert.Positive(t, count("/id/card-search/detail/102/"), "legacy keys cannot suppress validation")
	assert.Positive(t, count("/id/card-search/detail/103/"), "retryable records without Cards remain eligible")
	assert.Zero(t, count("/id/card-search/detail/104/"), "review-only records must not repeat ingestion")
	for _, record := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
		if record.UpstreamID == "103" {
			assert.NotNil(t, record.CardID)
		}
		if record.UpstreamID == "104" {
			assert.Nil(t, record.CardID)
			assert.NotEmpty(t, record.Reason)
		}
	}
	assert.Equal(t, "legacy raw", api.cardRow(t, legacy.ID).Raw)

	// Hosting starts with a confirmed link; duplicate-review tests own new cross-source admission.
	confirmed := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: "005", Name: "Collector", Category: "Pokémon", SourceImageURL: "https://static.tcgcollector.com/fixture/collector-image-v1", CreatedBy: entity.SourceTCGCollector, UpdatedBy: entity.SourceTCGCollector}
	require.NoError(t, api.db.Create(&confirmed).Error)
	confirmedSource := entity.CardSourceRecord{ExpansionSetID: set.ID, Source: entity.SourceTCGCollector, UpstreamID: "1", Number: "005/100", CardID: &confirmed.ID, AcceptedExpansionSetID: &set.ID, AcceptedNumber: "005/100"}
	require.NoError(t, api.db.Create(&confirmedSource).Error)
	collector, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: confirmed, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "1", Number: "005/100", ReferenceURL: "https://www.tcgcollector.com/cards/1/fixture"}})
	require.NoError(t, err)
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(assert.AnError).Once()
	imageService := service.NewCardImageService(crud.NewTransactor(api.db), crud.NewRepository[entity.Card](api.db), pokemonasia.NewIngester(api.db, api.store, 0), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)))
	_, err = imageService.Refresh(t.Context(), dto.CardImageRefresh{CardID: collector.Card.ID})
	require.Error(t, err)
	// The saved valid observation, not a changed listing or a cached detail page, owns the upload retry.
	collectorFixtureFile(t, dir, "sets-1-fixture.html", collectorFixtureList(t, []string{"005/100"}, "v2"))
	require.NoError(t, os.Remove(filepath.Join(dir, "cards-1-fixture.html")))
	selected = nil
	for _, step := range steps {
		if step.Name == "ingest-asia" || step.Name == "ingest-collector" || step.Name == "host-images" {
			selected = append(selected, step)
		}
	}
	worker = catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), selected, "final-test")
	handler = worker.Handler()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Once()
	fourth := run("/admin/catalog-runs")
	require.Equal(t, "success", catalogView(t, api, c.bearerHeader, fourth.Run.ID).Selected.State)
	collectorImages := count("/fixture/collector-image-v1")
	assert.Zero(t, count("/fixture/collector-image-v2"))
	for _, record := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
		if record.Source == entity.SourceTCGCollector && record.UpstreamID == "1" {
			assert.Equal(t, "hosted", record.ImageState)
			assert.False(t, record.Final)
		}
	}
	// Keep a failed Collector upload pending when the preferred Asia source becomes Final.
	_, err = ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: set.ID, LocalID: "005", SourceImageURL: "https://static.tcgcollector.com/fixture/collector-image-v3"}, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "1", Number: "005/100"}})
	require.NoError(t, err)
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", changedCollectorBody).Return(assert.AnError).Once()
	_, err = imageService.Refresh(t.Context(), dto.CardImageRefresh{CardID: collector.Card.ID})
	require.Error(t, err)
	mu.Lock()
	numbers["105"] = "005/100"
	mu.Unlock()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Once()
	fifth := run("/admin/catalog-runs")
	require.Equal(t, "success", catalogView(t, api, c.bearerHeader, fifth.Run.ID).Selected.State)
	assert.Positive(t, count("/id/card-search/detail/105/"), "a working Collector image cannot suppress the preferred Asia check")
	assert.Equal(t, collectorImages, count("/fixture/collector-image-v1"))
	for _, record := range sourceEvidence(t, api, c.bearerHeader, set.ID) {
		if record.Source == entity.SourceTCGCollector && record.UpstreamID == "1" {
			assert.Equal(t, "validated", record.ImageState)
			assert.Equal(t, "final", record.Work, "the Final Card skips all linked routine source work")
			assert.False(t, record.Final, "Collector evidence alone never proves Final")
		}
		if record.UpstreamID == "105" {
			assert.True(t, record.Final)
			require.NotNil(t, record.CardID)
			assert.Equal(t, collector.Card.ID, *record.CardID)
		}
	}
	missing := entity.Card{ExpansionSetID: set.ID, RarityID: c.promoRarity.ID, LocalID: "999", Name: "Legacy missing image", SourceImageURL: "https://asia.pokemon-card.com/fixture/legacy-missing", CreatedBy: entity.SourcePokemonAsia, UpdatedBy: entity.SourcePokemonAsia}
	require.NoError(t, api.db.Create(&missing).Error)
	warnings := run("/admin/catalog-runs")
	warningView := catalogView(t, api, c.bearerHeader, warnings.Run.ID).Selected
	assert.Equal(t, "success", warningView.State)
	require.NotNil(t, warningView.Outcomes.CardsWithoutHostedImage)
	assert.Positive(t, *warningView.Outcomes.CardsWithoutHostedImage, "legacy Cards without source records still need missing-image warnings")
	assert.Empty(t, api.cardRow(t, missing.ID).ImageKey)
}
