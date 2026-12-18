//go:build e2e

package routes

import (
	"encoding/binary"
	"fmt"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/mocks"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// TestCatalogE2EWorker serves only the ingestion step. No provider jobs run.
func TestCatalogE2EWorker(t *testing.T) {
	db, err := gorm.Open(postgres.Open("host=db user=cardstack password=cardstack dbname=cardstack sslmode=disable"))
	require.NoError(t, err)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](db))
	expansions := collectorFixture(t, "catalog-asia-expansions.html")
	list := collectorFixture(t, "catalog-asia-list.html")
	card := collectorFixture(t, "catalog-asia-card.html")
	image, err := os.ReadFile("testdata/duplicate-reviews/darkness-asia.png")
	require.NoError(t, err)
	readinessImages(t, func(w http.ResponseWriter, r *http.Request) {
		run, err := runs.FindActive(r.Context())
		if !assert.NoError(t, err) {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		// Repeated suites need fresh identities. Restart keeps the same run and records.
		prefix := fmt.Sprint(binary.BigEndian.Uint32(run.ID[12:]))
		var body string
		switch {
		case strings.HasPrefix(r.URL.Path, "/fixture/"):
			body = string(image)
		case strings.Contains(r.URL.Path, "/detail/"+prefix+"2/"):
			if run.AttemptNumber == 1 {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			body = strings.Replace(card, "001/100", "002/100", 1)
		case strings.Contains(r.URL.Path, "/detail/"+prefix+"1/"):
			body = card
		case r.URL.Query().Get("pageNo") != "1":
		case strings.Contains(r.URL.Path, "/list/"):
			body = strings.ReplaceAll(list, "/101/", "/"+prefix+"1/") + strings.ReplaceAll(list, "/101/", "/"+prefix+"2/")
		default:
			body = strings.ReplaceAll(expansions, "AS4D", "E"+prefix)
		}
		_, err = w.Write([]byte(body))
		assert.NoError(t, err)
	})
	store := mocks.NewMockObjectStore(t)
	store.EXPECT().Put(mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	store.EXPECT().Get(mock.Anything, mock.Anything).Return(image, nil).Maybe()
	source := pokemonasia.NewIngester(db, store, 0)
	cards := repository.NewCardRepository(crud.NewRepository[entity.Card](db))
	records := repository.NewCardSourceRepository(crud.NewRepository[entity.CardSourceRecord](db))
	tx := crud.NewTransactor(db)
	images := service.NewCatalogImageService(tx, cards, source, records)
	identity := service.NewCardIngestionService(tx, crud.NewRepository[entity.ExpansionSet](db), cards, records, pokemonasia.NewCardImageReader(0), crud.NewRepository[entity.CardEmbedding](db), store, mapper.ImageHost{})
	ingestion := service.NewCardIngestionRunService(identity, []service.CardDiscoverySource{{Source: entity.SourcePokemonAsia, Discover: source.Discover}}, images)
	worker := catalogrunner.NewWorker(t.Context(), runs, []catalogrunner.Step{{Name: entity.CatalogIngest, Ingest: ingestion.RepairFirst}}, "fixture")
	server := http.Server{Addr: ":8090", Handler: worker.Handler(), ReadHeaderTimeout: 5 * time.Second}
	require.NoError(t, server.ListenAndServe())
}
