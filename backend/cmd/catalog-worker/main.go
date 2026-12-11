// Command catalog-worker waits for authenticated catalog run requests.
package main

import (
	"context"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/imagetool"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/pokemonasia"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/objectstore"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	"github.com/itsLeonB/cardstack/backend/internal/provider/datasource"
	crud "github.com/itsLeonB/go-crud"
	"github.com/itsLeonB/ungerr"
	_ "github.com/joho/godotenv/autoload"
)

func main() {
	logger.Init("CatalogWorker")
	if err := run(); err != nil {
		logger.Fatal(err)
	}
}

func run() error {
	if env := os.Getenv("RAILWAY_ENVIRONMENT_NAME"); (env != "" && env != "production") || os.Getenv("APP_ENV") == config.PreviewAppEnv {
		return ungerr.Unknownf("catalog worker is disabled in preview; never copy production history or credentials")
	}
	if err := config.Load(); err != nil {
		return err
	}
	if strings.Contains(strings.ToLower(config.Global.Host), "-pooler") {
		return ungerr.Unknownf("catalog worker needs direct/session connections; DB_HOST must not use a -pooler host")
	}
	if os.Getenv("RAILWAY_ENVIRONMENT_NAME") == "production" && os.Getenv("PGSSLMODE") != "verify-full" {
		return ungerr.Unknownf("production catalog connections require PGSSLMODE=verify-full")
	}
	if config.Global.Token == "" {
		return ungerr.Unknown("CATALOG_WORKER_TOKEN is required")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if !config.Global.Configured() {
		return ungerr.Unknownf("R2 must be configured for the catalog worker")
	}
	if config.Global.APIKey == "" || config.Global.Model == "" || config.Global.BaseURL == "" {
		return ungerr.Unknownf("GEMINI_API_KEY, EMBEDDING_MODEL and IMAGE_BASE_URL are required for the complete catalog worker")
	}
	if err := imagetool.RequireVips(exec.LookPath); err != nil {
		return err
	}
	if os.Getenv("DISPLAY") == "" {
		return ungerr.Unknownf("DISPLAY is required for visible Collector capture; build backend/catalog-worker.Dockerfile")
	}
	cacheDir, err := os.UserCacheDir()
	if err != nil {
		return ungerr.Wrap(err, "locating Collector cache")
	}
	cacheDir = filepath.Join(cacheDir, "cardstack")
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return ungerr.Wrap(err, "creating Collector cache; mount a writable persistent volume owned by UID 65532")
	}
	probe, err := os.CreateTemp(cacheDir, ".startup-*")
	if err != nil {
		return ungerr.Wrap(err, "writing Collector cache; check persistent volume permissions")
	}
	if err := probe.Close(); err != nil {
		return ungerr.Wrap(err, "closing Collector cache probe")
	}
	if err := os.Remove(probe.Name()); err != nil {
		return ungerr.Wrap(err, "removing Collector cache probe")
	}
	pages, closeBrowser, err := tcgcollector.NewReadyBrowserSource(ctx, filepath.Join(cacheDir, "tcgcollector-chrome"))
	if err != nil {
		return err
	}
	defer closeBrowser()
	pages = tcgcollector.NewCacheSource(filepath.Join(cacheDir, "tcgcollector-pages"), pages)
	db, sqlDB, err := datasource.ProvideAndConfigureSQL(config.Global.DB)
	if err != nil {
		return err
	}
	defer func() {
		if err := sqlDB.Close(); err != nil {
			logger.Errorf("closing catalog database: %v", err)
		}
	}()
	steps, err := catalogrunner.Operations(ctx, db, objectstore.NewR2Store(config.Global.R2), pages, pokemonasia.DefaultRequestInterval)
	if err != nil {
		return err
	}
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](db))
	worker := catalogrunner.NewWorker(ctx, runs, steps, config.Global.Token)
	logger.Infof("catalog worker listening on port %s", config.Global.App.Port)
	return catalogrunner.Serve(ctx, worker, net.JoinHostPort("", config.Global.App.Port))
}
