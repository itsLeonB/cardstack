package routes

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/itsLeonB/cardstack/backend/assets"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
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
	"gorm.io/gorm"
)

func TestCatalogAttemptSavesImageCoverageAndTransfers(t *testing.T) {
	const secret = "media-report-test"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	sources := repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))
	identity := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), sources, pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Fallback", Category: "Pokémon", SourceImageURL: "https://static.tcgcollector.com/fallback.png"}
	saved, err := identity.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "collector-1", Number: "001"}})
	require.NoError(t, err)
	card.SourceImageURL = "https://asia.pokemon-card.com/missing.png"
	official, err := identity.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-1", Number: "001"}})
	require.NoError(t, err)
	require.Equal(t, saved.Card.ID, official.Card.ID)
	for _, item := range []struct{ number, path string }{{"002", "invalid"}, {"003", "download"}, {"004", "upload"}} {
		row := seedCatalogCard(t, api, c, item.number, "")
		record := entity.CardSourceRecord{Source: entity.SourcePokemonAsia, UpstreamID: item.number, Number: item.number, ExpansionSetID: c.set.ID, CardID: &row.ID, AcceptedNumber: item.number, AcceptedExpansionSetID: &c.set.ID, ImageURL: "https://asia.pokemon-card.com/" + item.path + ".png"}
		require.NoError(t, api.db.WithContext(t.Context()).Create(&record).Error)
	}
	pending := seedCatalogCard(t, api, c, "005", "cards/protected-image")
	require.NoError(t, api.db.WithContext(t.Context()).Model(&pending).Update("image_upload_pending", true).Error)
	staging := seedCatalogCard(t, api, c, "006", "")
	require.NoError(t, api.db.WithContext(t.Context()).Model(&staging).Updates(map[string]any{"image_key": "cards/" + staging.ID.String(), "image_upload_pending": true}).Error)
	relinked := seedCatalogCard(t, api, c, "007", "")
	linkedSource := entity.CardSourceRecord{Source: entity.SourceTCGCollector, UpstreamID: "007", Number: "007", ExpansionSetID: c.set.ID, CardID: &relinked.ID, AcceptedNumber: "007", AcceptedExpansionSetID: &c.set.ID, ImageState: "hosted", ValidatedImageVersion: "existing-version", HostedImageVersion: "existing-version", HostedImageKey: "cards/reused-hosted-image"}
	duplicateSource := linkedSource
	duplicateSource.UpstreamID = "007-alternate"
	require.NoError(t, api.db.WithContext(t.Context()).Create(&[]entity.CardSourceRecord{linkedSource, duplicateSource}).Error)
	body := readinessPNG(t, 90)
	serveImages := func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing.png":
			w.WriteHeader(http.StatusNotFound)
		case "/download.png":
			w.WriteHeader(http.StatusServiceUnavailable)
		case "/invalid.png":
			_, err := w.Write([]byte("invalid"))
			assert.NoError(t, err)
		default:
			_, err := w.Write(body)
			assert.NoError(t, err)
		}
	}
	api.store.EXPECT().Put(mock.Anything, mock.MatchedBy(func(key string) bool {
		return strings.HasPrefix(key, "cards/"+saved.Card.ID.String()+"/")
	}), "image/png", body).Return(nil).Once()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(assert.AnError).Twice()
	host := pokemonasia.NewIngester(api.db, api.store, 0)
	images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, sources)
	ingestion := service.NewCardIngestionRunService(identity, nil, images)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db))
	ready := make(chan struct{})
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{
		{Name: entity.CatalogIngest, Ingest: func(ctx context.Context) (entity.CatalogIngestionOutcomes, error) {
			select {
			case <-ready:
			case <-ctx.Done():
				return entity.CatalogIngestionOutcomes{}, ctx.Err()
			}
			return ingestion.RepairFirst(ctx)
		}},
		{Name: entity.CatalogHostImages, Run: images.Refresh},
	}, secret)
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	readinessImages(t, serveImages)
	close(ready)
	worker.Wait()
	for range 2 {
		attempt := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
		require.NotNil(t, attempt)
		require.Equal(t, "partially-failed", attempt.Status)
		assert.Equal(t, new(int64(2)), attempt.Summary.ImageRepairs)
		reports := attempt.Steps[1].Evidence
		require.NotEmpty(t, reports)
		changes := map[string]int64{}
		snapshots := map[string]int64{}
		for _, report := range reports {
			for _, count := range report.Counts {
				require.NotNil(t, count.Value)
				if count.Kind == "attempt-change" {
					changes[count.Name] += *count.Value
				} else {
					snapshots[count.Name] = *count.Value
				}
			}
		}
		assert.Equal(t, int64(2), changes["Image repairs"], "upload and hosted-image relink each count once")
		assert.Equal(t, int64(1), changes["Newly hosted images"])
		assert.Equal(t, int64(2), changes["Download failures"])
		assert.Equal(t, int64(2), changes["Upload failures"])
		assert.Equal(t, int64(3), snapshots["Cards with a hosted image"])
		assert.Equal(t, int64(4), snapshots["Cards without a hosted image"])
		assert.Equal(t, int64(2), snapshots["Cards using fallback"])
		assert.Equal(t, int64(4), snapshots["Valid Source images"])
		assert.Equal(t, int64(1), snapshots["Missing Source images"])
		assert.Equal(t, int64(1), snapshots["Invalid Source images"])
		assert.Equal(t, entity.CatalogIngest, reports[0].Origin)
	}
}

func TestCatalogAttemptSavesAssetsByType(t *testing.T) {
	const secret = "asset-report-test"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	content, err := assets.Series.ReadFile("series/evolusi-mega.webp")
	require.NoError(t, err)
	for _, row := range []entity.Series{
		{GameID: c.set.GameID, Code: "evolusi-mega", Name: "Already", ImageKey: service.SeriesLogoKey("evolusi-mega", content)},
		{GameID: c.set.GameID, Code: "scarlet-violet", Name: "New"},
		{GameID: c.set.GameID, Code: "not-bundled", Name: "Missing"},
	} {
		require.NoError(t, api.db.WithContext(t.Context()).Create(&row).Error)
	}
	for _, row := range []entity.ExpansionSet{
		{GameID: c.set.GameID, LocaleID: c.set.LocaleID, CreatedBy: entity.SourceAdmin, UpdatedBy: entity.SourceAdmin, Code: "DONE", Name: "Done", ImageKey: "original", CoverKey: "cover", LogoKey: "logo"},
		{GameID: c.set.GameID, LocaleID: c.set.LocaleID, CreatedBy: entity.SourceAdmin, UpdatedBy: entity.SourceAdmin, Code: "NEW", Name: "New", ImageKey: "new-original", SourceLogoURL: "https://static.tcgcollector.com/logo.png"},
		{GameID: c.set.GameID, LocaleID: c.set.LocaleID, CreatedBy: entity.SourceAdmin, UpdatedBy: entity.SourceAdmin, Code: "FAIL", Name: "Failed", ImageKey: "fail-original", SourceLogoURL: "https://static.tcgcollector.com/denied.png"},
	} {
		require.NoError(t, api.db.WithContext(t.Context()).Create(&row).Error)
	}
	absent := entity.ExpansionSet{GameID: c.set.GameID, LocaleID: c.set.LocaleID, Code: "ABSENT", Name: "Absent logo", CoverKey: "cover", CreatedBy: entity.SourceAdmin, UpdatedBy: entity.SourceAdmin, SourceLogoURL: "https://static.tcgcollector.com/absent.png"}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&absent).Error)
	logoBody := readinessPNG(t, 80)
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", logoBody).Return(nil).Once()
	ready := make(chan struct{})
	assetImages := mocks.NewMockAssetImageService(t)
	assetImages.EXPECT().HostSeries(mock.Anything, mock.Anything).Return("series/new.webp", nil).Once()
	assetImages.EXPECT().PresizeCover(mock.Anything, mock.MatchedBy(func(req dto.SetCoverRequest) bool { return req.ImageKey == "new-original" })).Return("covers/new.webp", nil).Once()
	assetImages.EXPECT().PresizeCover(mock.Anything, mock.MatchedBy(func(req dto.SetCoverRequest) bool { return req.ImageKey == "fail-original" })).Return("", &apperr.CatalogPartialError{Err: assert.AnError}).Once()
	source := pokemonasia.NewIngester(api.db, api.store, 0)
	assetService := service.NewCatalogAssetService(crud.NewTransactor(api.db), crud.NewRepository[entity.Series](api.db), crud.NewRepository[entity.ExpansionSet](api.db), assetImages, source)
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{
		{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }},
		{Name: entity.CatalogHostImages, Run: func(ctx context.Context) error {
			select {
			case <-ready:
			case <-ctx.Done():
				return ctx.Err()
			}
			return source.HostSetLogos(ctx)
		}},
		{Name: entity.CatalogHostAssets, Run: assetService.Host},
	}, secret)
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/denied.png":
			w.WriteHeader(http.StatusForbidden)
		case "/absent.png":
			w.WriteHeader(http.StatusNotFound)
		default:
			_, err := w.Write(logoBody)
			assert.NoError(t, err)
		}
	})
	close(ready)
	worker.Wait()
	attempt := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
	require.NotNil(t, attempt)
	counts := map[string]map[string]int64{}
	for _, report := range attempt.Steps[2].Evidence {
		counts[report.Name] = map[string]int64{}
		for _, count := range report.Counts {
			require.NotNil(t, count.Value)
			counts[report.Name][count.Name] = *count.Value
		}
	}
	assert.Equal(t, map[string]int64{"Already hosted": 1, "Newly hosted": 1, "Missing": 1, "Failed": 0}, counts["Series logos"])
	assert.Equal(t, map[string]int64{"Already hosted": 2, "Newly hosted": 1, "Missing": 1, "Failed": 1}, counts["Expansion Set covers"])
	assert.Equal(t, map[string]int64{"Already hosted": 1, "Newly hosted": 1, "Missing": 2, "Failed": 1}, counts["Expansion Set logos"])
}

func TestCatalogUnavailableAssetsAreWarnings(t *testing.T) {
	const secret = "missing-assets"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	source := pokemonasia.NewIngester(api.db, api.store, 0)
	assets := service.NewCatalogAssetService(crud.NewTransactor(api.db), crud.NewRepository[entity.Series](api.db), crud.NewRepository[entity.ExpansionSet](api.db), mocks.NewMockAssetImageService(t), source)
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{
		{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }},
		{Name: entity.CatalogHostImages, Run: source.HostSetLogos},
		{Name: entity.CatalogHostAssets, Run: assets.Host},
	}, secret)
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	selected := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected
	require.NotNil(t, selected.Attempt)
	assert.Equal(t, "success", selected.State)
	assert.Equal(t, "completed-with-warnings", selected.Attempt.Status)
	assert.Equal(t, "completed-with-warnings", selected.Attempt.Steps[2].Status)
	assert.Positive(t, selected.Attempt.Summary.WarningGroups, "missing asset categories must appear in the summary")
}

func TestCatalogImageRepairCountExcludesFailedWritesAndKeepsFallbackSuccess(t *testing.T) {
	const secret = "repair-write-failure"
	var handler http.Handler
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { handler.ServeHTTP(w, r) }))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: secret})
	c := api.seedAdminCatalog(t)
	seedCatalogCard(t, api, c, "001", "")
	fallback := seedCatalogCard(t, api, c, "002", "")
	failed := seedCatalogCard(t, api, c, "003", "")
	records := []entity.CardSourceRecord{}
	for _, source := range []string{entity.SourcePokemonAsia, entity.SourceTCGCollector} {
		records = append(records, entity.CardSourceRecord{Source: source, UpstreamID: source, Number: "002", ExpansionSetID: c.set.ID, CardID: &fallback.ID, AcceptedNumber: "002", AcceptedExpansionSetID: &c.set.ID, ImageURL: "https://fixture/" + source})
	}
	require.NoError(t, api.db.WithContext(t.Context()).Create(&records).Error)
	body := readinessPNG(t, 90)
	host := mocks.NewMockCardImageHost(t)
	host.EXPECT().FetchCardImage(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, card entity.Card) (dto.SourceCardImage, error) {
		if card.SourceImageURL == "https://fixture/"+entity.SourcePokemonAsia {
			return dto.SourceCardImage{}, assert.AnError
		}
		source := entity.SourcePokemonAsia
		if card.ID == fallback.ID {
			source = entity.SourceTCGCollector
		}
		return dto.SourceCardImage{Source: source, Key: "cards/" + card.ID.String() + "/new", Version: "new-version", Body: body}, nil
	})
	host.EXPECT().StoreCardImage(mock.Anything, mock.Anything).Return(nil).Times(3)
	require.NoError(t, api.db.Callback().Update().Before("gorm:update").Register("fail-final-image-write", func(db *gorm.DB) {
		if card, ok := db.Statement.Dest.(*entity.Card); ok && card.ID == failed.ID && card.ImageVersion == "new-version" {
			db.Error = assert.AnError
		}
	}))
	defer func() { require.NoError(t, api.db.Callback().Update().Remove("fail-final-image-write")) }()
	images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)))
	worker := catalogrunner.NewWorker(t.Context(), repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](api.db)), []catalogrunner.Step{{Name: entity.CatalogIngest, Run: func(context.Context) error { return nil }}, {Name: entity.CatalogHostImages, Run: images.Refresh}}, secret)
	handler = worker.Handler()
	admitted := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	worker.Wait()
	saved := catalogView(t, api, c.bearerHeader, admitted.Run.ID).Selected.Attempt
	require.NotNil(t, saved)
	assert.Equal(t, "failed", saved.Status)
	assert.Equal(t, new(int64(2)), saved.Summary.ImageRepairs, "keep the earlier repair and successful fallback, not the failed final write")
}
