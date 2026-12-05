package routes

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/pgvector/pgvector-go"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

var catalogPNG = []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a, 0, 0, 0, 0, 0, 0, 0, 0}

func TestCatalogImagesPreserveAdminBaselineAndGuardStaleVectors(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := seedCatalogCard(t, api, c, "freshness", "cards/admin-photo")
	require.NoError(t, api.db.Model(&card).Updates(map[string]any{"updated_by": entity.SourceAdmin, "name": "Admin metadata", "image_version": "admin-v1"}).Error)
	host := mocks.NewMockCardImageHost(t)
	var revision atomic.Int32
	var stores atomic.Int32
	host.EXPECT().FetchCardImage(mock.Anything, mock.Anything).RunAndReturn(func(_ context.Context, row entity.Card) (dto.SourceCardImage, error) {
		content := append(append([]byte{}, catalogPNG...), byte(revision.Load()))
		version := fmt.Sprintf("%x", sha256.Sum256(content))
		return dto.SourceCardImage{Body: content, ContentType: "image/png", Version: version, Key: "cards/" + row.ID.String() + "/source/" + version}, nil
	})
	host.EXPECT().StoreCardImage(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, dto.SourceCardImage) error { stores.Add(1); return nil })
	images := service.NewCatalogImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db)))
	// An Admin image's first observation is only a baseline, never permission to overwrite it.
	require.NoError(t, images.Refresh(t.Context()))
	baseline := api.cardRow(t, card.ID)
	assert.Equal(t, "cards/admin-photo", baseline.ImageKey)
	assert.NotEmpty(t, baseline.UpstreamImageVersion)
	assert.Zero(t, stores.Load())
	require.NoError(t, images.Refresh(t.Context()))
	require.NoError(t, api.db.Model(&card).Update("source_image_url", "https://asia.pokemon-card.com/new-url").Error)
	require.NoError(t, images.Refresh(t.Context()))
	assert.Zero(t, stores.Load(), "a URL change alone must not overwrite Admin bytes")
	vector := make([]float32, 1536)
	vector[0] = 1
	repo := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
	require.NoError(t, repo.Upsert(t.Context(), []entity.CardEmbedding{{CardID: card.ID, Model: api.model, Source: "catalog", ImageVersion: "admin-v1", Embedding: pgvector.NewVector(vector)}}))
	revision.Store(1)
	require.NoError(t, images.Refresh(t.Context()))
	current := api.cardRow(t, card.ID)
	assert.Equal(t, int32(1), stores.Load())
	assert.NotEqual(t, baseline.UpstreamImageVersion, current.ImageVersion)
	assert.Equal(t, current.UpstreamImageVersion, current.ImageVersion)
	assert.Equal(t, entity.SourceAdmin, current.UpdatedBy)
	assert.Equal(t, "Admin metadata", current.Name)
	states, err := repo.CountEmbeddingStates(t.Context(), api.model, "catalog", c.set.Code)
	require.NoError(t, err)
	assert.Zero(t, states.Embedded)
	nearest, err := repo.NearestCards(t.Context(), api.model, vector, 10, repository.ScanFilter{})
	require.NoError(t, err)
	assert.Empty(t, nearest)
	ready, err := repository.NewMatchRepository(crud.NewRepository[entity.Card](api.db)).HasCatalogArt(t.Context(), api.model, card.ID)
	require.NoError(t, err)
	assert.False(t, ready)
}

func TestCatalogDelayedHostingPreservesLaterAdminUpload(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := seedCatalogCard(t, api, c, "delayed", "")
	entered, release := make(chan struct{}), make(chan struct{})
	host := mocks.NewMockCardImageHost(t)
	host.EXPECT().FetchCardImage(mock.Anything, mock.Anything).Return(dto.SourceCardImage{Version: "source-version", Key: "cards/source-version"}, nil).Once()
	host.EXPECT().StoreCardImage(mock.Anything, mock.Anything).RunAndReturn(func(context.Context, dto.SourceCardImage) error { close(entered); <-release; return nil }).Once()
	done := make(chan error, 1)
	go func() {
		_, err := service.NewCardImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))).Refresh(t.Context(), dto.CardImageRefresh{CardID: card.ID})
		done <- err
	}()
	<-entered
	staging := "cards/" + card.ID.String()
	api.store.EXPECT().PresignPut(mock.Anything, staging, "image/png", mock.Anything).Return("https://bucket.test/upload", time.Now().Add(time.Minute), nil).Once()
	require.Equal(t, http.StatusOK, api.Post("/admin/cards/"+card.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/png"}).Code)
	api.store.EXPECT().Get(mock.Anything, staging).Return(catalogPNG, nil).Once()
	api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", catalogPNG).Return(nil).Once()
	res := api.Post("/admin/cards/"+card.ID.String()+"/image-confirm", c.bearerHeader)
	require.Equal(t, http.StatusOK, res.Code, res.Body.String())
	saved := api.cardRow(t, card.ID)
	close(release)
	require.NoError(t, <-done)
	assert.Equal(t, saved.ImageKey, api.cardRow(t, card.ID).ImageKey)
	assert.Equal(t, saved.ImageVersion, api.cardRow(t, card.ID).ImageVersion)
	assert.NotEqual(t, staging, saved.ImageKey)
}

func TestCatalogExpiredUploadAllowsSourceRefresh(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := seedCatalogCard(t, api, c, "abandoned-upload", "cards/immutable-admin-photo")
	require.NoError(t, api.db.Model(&card).Updates(map[string]any{"updated_by": entity.SourceAdmin, "image_version": "admin-photo-v1", "upstream_image_version": "previous-upstream", "image_upload_pending": true, "image_upload_expires_at": time.Now().Add(-time.Minute)}).Error)
	host := mocks.NewMockCardImageHost(t)
	host.EXPECT().FetchCardImage(mock.Anything, mock.Anything).Return(dto.SourceCardImage{Version: "fresh-source", Key: "cards/fresh-source"}, nil).Once()
	host.EXPECT().StoreCardImage(mock.Anything, mock.Anything).Return(nil).Once()
	_, err := service.NewCardImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))).Refresh(t.Context(), dto.CardImageRefresh{CardID: card.ID})
	require.NoError(t, err)
	saved := api.cardRow(t, card.ID)
	assert.Equal(t, "fresh-source", saved.UpstreamImageVersion)
	assert.False(t, saved.ImageUploadPending)
	assert.Equal(t, entity.SourceAdmin, saved.UpdatedBy)
}

func TestCatalogExpiredUploadsKeepOnlyConfirmedVectors(t *testing.T) {
	for _, immutable := range []bool{false, true} {
		t.Run(fmt.Sprintf("immutable=%t", immutable), func(t *testing.T) {
			api := catalogTestAPI(t)
			c := api.seedAdminCatalog(t)
			card := seedCatalogCard(t, api, c, "expired-vector", "")
			staging := "cards/" + card.ID.String()
			key, version := staging, ""
			if immutable {
				key, version = staging+"/admin/confirmed", "confirmed-v1"
			}
			require.NoError(t, api.db.Model(&card).Updates(map[string]any{"image_key": key, "image_version": version, "updated_by": entity.SourceAdmin, "upstream_image_version": "unchanged-upstream"}).Error)
			vector := make([]float32, 1536)
			vector[0] = 1
			embeddings := repository.NewEmbeddingRepository(crud.NewRepository[entity.CardEmbedding](api.db))
			require.NoError(t, embeddings.Upsert(t.Context(), []entity.CardEmbedding{{CardID: card.ID, Model: api.model, Source: "catalog", ImageVersion: version, Embedding: pgvector.NewVector(vector)}}))
			nearest, err := embeddings.NearestCards(t.Context(), api.model, vector, 10, repository.ScanFilter{})
			require.NoError(t, err)
			require.Len(t, nearest, 1, "the original confirmed image must be scannable")

			api.store.EXPECT().PresignPut(mock.Anything, staging, "image/png", mock.Anything).Return("https://bucket.test/upload", time.Now().Add(time.Minute), nil).Once()
			response := api.Post("/admin/cards/"+card.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/png"})
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			require.NoError(t, api.db.Model(&card).Update("image_upload_expires_at", time.Now().Add(-time.Minute)).Error)
			host := mocks.NewMockCardImageHost(t)
			host.EXPECT().FetchCardImage(mock.Anything, mock.Anything).Return(dto.SourceCardImage{Version: "unchanged-upstream", Key: staging + "/source/unchanged-upstream"}, nil).Once()
			_, err = service.NewCardImageService(crud.NewTransactor(api.db), repository.NewCardRepository(crud.NewRepository[entity.Card](api.db)), host, repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](api.db))).Refresh(t.Context(), dto.CardImageRefresh{CardID: card.ID})
			require.NoError(t, err)
			assert.False(t, api.cardRow(t, card.ID).ImageUploadPending)
			nearest, err = embeddings.NearestCards(t.Context(), api.model, vector, 10, repository.ScanFilter{})
			require.NoError(t, err)
			if immutable {
				assert.Len(t, nearest, 1, "expiry preserves the untouched immutable photo")
			} else {
				assert.Empty(t, nearest, "expiry must not trust unconfirmed bytes at the legacy staging key")
			}
			pending, err := embeddings.ListPendingCards(t.Context(), api.model, "catalog", c.set.Code)
			require.NoError(t, err)
			assert.Empty(t, pending, "unconfirmed staging bytes must not become eligible for embedding")

			body := append(append([]byte{}, catalogPNG...), 7)
			confirmed := fmt.Sprintf("%s/admin/%x", staging, sha256.Sum256(body))
			api.store.EXPECT().Get(mock.Anything, staging).Return(body, nil).Once()
			api.store.EXPECT().Put(mock.Anything, confirmed, "image/png", body).Return(nil).Once()
			response = api.Post("/admin/cards/"+card.ID.String()+"/image-confirm", c.bearerHeader)
			require.Equal(t, http.StatusOK, response.Code, response.Body.String())
			assert.Equal(t, confirmed, api.cardRow(t, card.ID).ImageKey)
			nearest, err = embeddings.NearestCards(t.Context(), api.model, vector, 10, repository.ScanFilter{})
			require.NoError(t, err)
			assert.Empty(t, nearest, "the confirmed replacement still needs its own vector")
		})
	}
}

func TestAdminUploadSameStagingKeyUsesFullContentVersions(t *testing.T) {
	api := catalogTestAPI(t)
	c := api.seedAdminCatalog(t)
	card := seedCatalogCard(t, api, c, "admin-version", "cards/previous-valid")
	staging := "cards/" + card.ID.String()
	var previous entity.Card
	for _, tail := range []byte{1, 2} {
		body := append(append([]byte{}, catalogPNG...), tail)
		api.store.EXPECT().PresignPut(mock.Anything, staging, "image/png", mock.Anything).Return("https://bucket.test/upload", time.Now().Add(time.Minute), nil).Once()
		require.Equal(t, http.StatusOK, api.Post("/admin/cards/"+card.ID.String()+"/image-upload", c.bearerHeader, map[string]any{"contentType": "image/png"}).Code)
		api.store.EXPECT().Get(mock.Anything, staging).Return(body, nil).Once()
		api.store.EXPECT().Put(mock.Anything, mock.Anything, "image/png", body).Return(nil).Once()
		response := api.Post("/admin/cards/"+card.ID.String()+"/image-confirm", c.bearerHeader)
		require.Equal(t, http.StatusOK, response.Code, response.Body.String())
		current := api.cardRow(t, card.ID)
		assert.NotEmpty(t, current.ImageVersion)
		assert.NotEqual(t, previous.ImageVersion, current.ImageVersion)
		assert.NotEqual(t, previous.ImageKey, current.ImageKey)
		assert.NotEqual(t, staging, current.ImageKey)
		previous = current
	}
}
