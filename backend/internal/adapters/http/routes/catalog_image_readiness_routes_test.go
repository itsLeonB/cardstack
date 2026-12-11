package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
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

func readinessPNG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	if shade > 0 {
		img.Set(0, 0, color.NRGBA{R: shade, A: 255})
	}
	var body bytes.Buffer
	require.NoError(t, png.Encode(&body, img))
	return body.Bytes()
}

func readinessImages(t *testing.T, serve http.HandlerFunc) {
	t.Helper()
	server := httptest.NewTLSServer(serve)
	transport := server.Client().Transport.(*http.Transport).Clone()
	transport.TLSClientConfig.ServerName = "example.com"
	transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	previous := http.DefaultTransport
	http.DefaultTransport = transport
	t.Cleanup(func() { http.DefaultTransport = previous; transport.CloseIdleConnections(); server.Close() })
}

func readinessRecords(t *testing.T, api testAPI, c adminCatalog) []map[string]any {
	t.Helper()
	response := api.Get("/admin/card-source-records?expansionSetId="+c.set.ID.String(), c.bearerHeader)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var out struct {
		Data []map[string]any `json:"data"`
	}
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &out))
	return out.Data
}

func TestCatalogImageReadinessKeepsFallbackUntilAsiaHostingSucceeds(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
	card := entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Collector", Category: "Pokémon", SourceImageURL: "https://static.tcgcollector.com/collector.png"}
	saved, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourceTCGCollector, UpstreamID: "collector-1", Number: "001"}})
	require.NoError(t, err)
	card.Name, card.SourceImageURL = "Asia", "https://asia.pokemon-card.com/asia.png"
	official, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-1", Number: "001"}})
	require.NoError(t, err)
	require.Equal(t, saved.Card.ID, official.Card.ID)
	collectorBody, asiaBody := readinessPNG(t, 80), readinessPNG(t, 160)
	asiaStatus := http.StatusNotFound
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/asia.png" || r.URL.Path == "/asia-new.png" {
			w.WriteHeader(asiaStatus)
			if asiaStatus == http.StatusOK {
				_, writeErr := w.Write(asiaBody)
				assert.NoError(t, writeErr)
			}
			return
		}
		_, writeErr := w.Write(collectorBody)
		assert.NoError(t, writeErr)
	})
	host := pokemonasia.NewIngester(api.db, api.store, 0)
	images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)))
	// Source-limited ingestion must not gain Collector access from the shared image policy.
	_, err = service.NewCardImageService(crud.NewTransactor(api.db), crud.NewRepository[entity.Card](api.db), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))).Refresh(t.Context(), dto.CardImageRefresh{CardID: saved.Card.ID, Source: entity.SourcePokemonAsia})
	require.NoError(t, err)
	require.Empty(t, api.cardRow(t, saved.Card.ID).ImageKey)
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", collectorBody).Return(nil).Once()
	require.NoError(t, images.Refresh(t.Context()))
	fallback := api.cardRow(t, saved.Card.ID)
	assert.NotEmpty(t, fallback.ImageKey)
	assert.Equal(t, entity.SourcePokemonAsia, fallback.UpdatedBy)
	assert.Equal(t, entity.SourceTCGCollector, fallback.CreatedBy)
	records := readinessRecords(t, api, c)
	require.Len(t, records, 2)
	assert.Equal(t, "missing", records[0]["imageState"])
	assert.Equal(t, "hosted", records[1]["imageState"])
	assert.Equal(t, true, records[1]["selected"])
	assert.Equal(t, false, records[1]["final"])

	asiaStatus = http.StatusServiceUnavailable
	require.Error(t, images.Refresh(t.Context()))
	assert.Equal(t, fallback.ImageKey, api.cardRow(t, saved.Card.ID).ImageKey)
	records = readinessRecords(t, api, c)
	assert.Equal(t, "fetch-failed", records[0]["imageState"])
	assert.Equal(t, true, records[1]["selected"])

	asiaStatus = http.StatusOK
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", asiaBody).Return(assert.AnError).Once()
	require.Error(t, images.Refresh(t.Context()))
	assert.Equal(t, fallback.ImageKey, api.cardRow(t, saved.Card.ID).ImageKey)
	records = readinessRecords(t, api, c)
	assert.Equal(t, "validated", records[0]["imageState"])
	assert.Empty(t, records[0]["hostedImageVersion"])

	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", asiaBody).Return(nil).Once()
	summary, err := host.HostMissingImages(t.Context(), c.set.Code)
	require.NoError(t, err)
	require.Empty(t, summary.Failures)
	records = readinessRecords(t, api, c)
	assert.Equal(t, "hosted", records[0]["imageState"])
	assert.Equal(t, records[0]["validatedImageVersion"], records[0]["hostedImageVersion"])
	assert.Equal(t, true, records[0]["selected"])
	assert.Equal(t, true, records[0]["final"])
	assert.Equal(t, false, records[1]["selected"])
	assert.NotEqual(t, fallback.ImageKey, api.cardRow(t, saved.Card.ID).ImageKey)
	// A new address and an outage cannot downgrade the working Asia image.
	selectedAsia := api.cardRow(t, saved.Card.ID)
	card.SourceImageURL = "https://asia.pokemon-card.com/asia-new.png"
	_, err = ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-1", Number: "001"}})
	require.NoError(t, err)
	asiaStatus = http.StatusServiceUnavailable
	require.Error(t, images.Refresh(t.Context()))
	assert.Equal(t, selectedAsia.ImageKey, api.cardRow(t, saved.Card.ID).ImageKey)
	records = readinessRecords(t, api, c)
	assert.Equal(t, true, records[0]["selected"])
	assert.Equal(t, false, records[1]["selected"])
	// Switching sources alone is not an upstream content change for an Admin photo.
	staging := "cards/" + saved.Card.ID.String()
	api.store.EXPECT().PresignPut(mock.Anything, staging, "image/png", mock.Anything).Return("https://bucket.test/upload", time.Now().Add(time.Minute), nil).Once()
	response := api.Post("/admin/cards/"+saved.Card.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/png"})
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	api.store.EXPECT().Get(mock.Anything, staging).Return(catalogPNG, nil).Once()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", catalogPNG).Return(nil).Once()
	response = api.Post("/admin/cards/"+saved.Card.ID.String()+"/image-confirm", c.bearerHeader)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	admin := api.cardRow(t, saved.Card.ID)
	require.Error(t, images.Refresh(t.Context()))
	assert.Equal(t, admin.ImageKey, api.cardRow(t, saved.Card.ID).ImageKey)
}

func TestCatalogImageReadinessRejectsUnprovenAsiaImages(t *testing.T) {
	for _, tc := range []struct {
		name, url, state string
		status           int
		body             []byte
	}{
		{"no address", "", "missing", 200, nil},
		{"absent", "https://asia.pokemon-card.com/image.png", "missing", 404, nil},
		{"outage", "https://asia.pokemon-card.com/image.png", "fetch-failed", 503, nil},
		{"corrupt PNG", "https://asia.pokemon-card.com/image.png", "invalid", 200, catalogPNG},
		{"known placeholder", "https://asia.pokemon-card.com/no_image.png", "invalid", 200, readinessPNG(t, 90)},
		{"blank PNG", "https://asia.pokemon-card.com/image.png", "invalid", 200, readinessPNG(t, 0)},
		{"Collector address is not Asia proof", "https://static.tcgcollector.com/image.png", "invalid", 200, readinessPNG(t, 90)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			card := seedCatalogCard(t, api, c, "001", "cards/legacy-hosted")
			require.NoError(t, api.db.Model(&card).Update("source_image_url", tc.url).Error)
			ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
			card.SourceImageURL = tc.url
			_, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: card, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-1", Number: "001"}})
			require.NoError(t, err)
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, writeErr := w.Write(tc.body)
				assert.NoError(t, writeErr)
			})
			images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), pokemonasia.NewIngester(api.db, api.store, 0), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)))
			err = images.Refresh(t.Context())
			if tc.state == "fetch-failed" {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
			}
			records := readinessRecords(t, api, c)
			require.Len(t, records, 1)
			assert.Equal(t, tc.state, records[0]["imageState"])
			assert.Equal(t, false, records[0]["final"])
			assert.Equal(t, false, records[0]["selected"])
			assert.Empty(t, records[0]["hostedImageVersion"])
			assert.Equal(t, "cards/legacy-hosted", api.cardRow(t, card.ID).ImageKey)
		})
	}
}

func TestCatalogLinkedImageWorkPreservesConcurrentAdminUpload(t *testing.T) {
	for _, stage := range []string{"fetch", "PUT"} {
		t.Run(stage, func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			ingestion := service.NewCardIngestionService(crud.NewTransactor(api.db), crud.NewRepository[entity.ExpansionSet](api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)), pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](api.db), api.store, mapper.ImageHost{})
			result, err := ingestion.Save(t.Context(), dto.IngestCardRequest{Card: entity.Card{ExpansionSetID: c.set.ID, RarityID: c.promoRarity.ID, LocalID: "001", Name: "Asia", Category: "Pokémon", SourceImageURL: "https://asia.pokemon-card.com/image.png"}, Observation: dto.CardSourceObservation{Source: entity.SourcePokemonAsia, UpstreamID: "asia-1", Number: "001"}})
			require.NoError(t, err)
			body := readinessPNG(t, 90)
			servedBody := body
			entered, release := make(chan struct{}), make(chan struct{})
			var once, enterOnce sync.Once
			unblock := func() { once.Do(func() { close(release) }) }
			defer unblock()
			readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
				if stage == "fetch" {
					enterOnce.Do(func() { close(entered) })
					<-release
				}
				_, writeErr := w.Write(servedBody)
				assert.NoError(t, writeErr)
			})
			if stage == "PUT" {
				api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).RunAndReturn(func(context.Context, string, string, []byte) error { close(entered); <-release; return nil }).Once()
			}
			images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), pokemonasia.NewIngester(api.db, api.store, 0), repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)))
			done := make(chan error, 1)
			go func() { done <- images.Refresh(t.Context()) }()
			select {
			case <-entered:
			case <-time.After(10 * time.Second):
				t.Fatal("source image work did not start")
			}
			staging := "cards/" + result.Card.ID.String()
			api.store.EXPECT().PresignPut(mock.Anything, staging, "image/png", mock.Anything).Return("https://bucket.test/upload", time.Now().Add(time.Minute), nil).Once()
			response := api.Post("/admin/cards/"+result.Card.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/png"})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			api.store.EXPECT().Get(mock.Anything, staging).Return(catalogPNG, nil).Once()
			api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", catalogPNG).Return(nil).Once()
			response = api.Post("/admin/cards/"+result.Card.ID.String()+"/image-confirm", c.bearerHeader)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			admin := api.cardRow(t, result.Card.ID)
			unblock()
			require.NoError(t, <-done)
			after := api.cardRow(t, result.Card.ID)
			assert.Equal(t, admin.ImageKey, after.ImageKey)
			assert.Equal(t, admin.ImageVersion, after.ImageVersion)
			assert.Equal(t, admin.ImageEditRevision, after.ImageEditRevision)
			// A later repair still cannot replace a protected Admin photo.
			require.NoError(t, images.Refresh(t.Context()))
			assert.Equal(t, admin.ImageKey, api.cardRow(t, result.Card.ID).ImageKey)
			records := readinessRecords(t, api, c)
			require.Len(t, records, 1)
			assert.Equal(t, false, records[0]["final"])
			assert.Empty(t, records[0]["hostedImageVersion"])
			// A real upstream change can replace the photo, but a failed PUT cannot.
			servedBody = readinessPNG(t, 180)
			api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", servedBody).Return(assert.AnError).Once()
			require.Error(t, images.Refresh(t.Context()))
			assert.Equal(t, admin.ImageKey, api.cardRow(t, result.Card.ID).ImageKey)
			api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", servedBody).Return(nil).Once()
			require.NoError(t, images.Refresh(t.Context()))
			refreshed := api.cardRow(t, result.Card.ID)
			assert.NotEqual(t, admin.ImageKey, refreshed.ImageKey)
			assert.Equal(t, entity.SourceAdmin, refreshed.UpdatedBy)
			assert.Equal(t, admin.Name, refreshed.Name)
			// A hosted source proof does not disable later Admin-owned image checks.
			servedBody = readinessPNG(t, 210)
			api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", servedBody).Return(nil).Once()
			require.NoError(t, images.Refresh(t.Context()))
			assert.NotEqual(t, refreshed.ImageKey, api.cardRow(t, result.Card.ID).ImageKey)
		})
	}
}
