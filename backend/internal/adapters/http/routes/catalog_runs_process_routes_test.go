package routes

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/job/catalogrunner"
	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/repository"
	crud "github.com/itsLeonB/go-crud"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSimpleCatalogWorkerProcess(t *testing.T) {
	if os.Getenv("SIMPLE_CATALOG_PROCESS") != "1" {
		return
	}
	db, _ := openTestDB(t)
	runs := repository.NewCatalogRunRepository(crud.NewRepository[entity.CatalogRun](db))
	game, err := uuid.Parse(os.Getenv("SIMPLE_CATALOG_GAME"))
	require.NoError(t, err)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	worker := catalogrunner.NewWorker(ctx, runs, []catalogrunner.Step{
		{Name: "ingest-asia", Run: func(ctx context.Context) error {
			return db.WithContext(ctx).Create(&entity.Series{GameID: game, Code: "process-marker", Name: "Committed before crash"}).Error
		}},
		{Name: "host-images", Run: func(ctx context.Context) error {
			if _, err := os.Stat(os.Getenv("SIMPLE_CATALOG_REPAIRED")); err == nil {
				return nil
			}
			if err := os.WriteFile(os.Getenv("SIMPLE_CATALOG_ENTERED"), []byte("entered"), 0600); err != nil {
				return err
			}
			<-ctx.Done()
			return ctx.Err()
		}},
	}, "process-secret")
	require.NoError(t, catalogrunner.Serve(ctx, worker, os.Getenv("SIMPLE_CATALOG_ADDRESS")))
}

func startSimpleCatalogProcess(t *testing.T, address string, game uuid.UUID, entered, repaired string) *exec.Cmd {
	t.Helper()
	executable, err := os.Executable()
	require.NoError(t, err)
	cmd := exec.Command(executable, "-test.run=^TestSimpleCatalogWorkerProcess$", "-test.v")
	cmd.Env = append(os.Environ(), "SIMPLE_CATALOG_PROCESS=1", "SIMPLE_CATALOG_ADDRESS="+address, "SIMPLE_CATALOG_GAME="+game.String(), "SIMPLE_CATALOG_ENTERED="+entered, "SIMPLE_CATALOG_REPAIRED="+repaired)
	log, err := os.Create(filepath.Join(t.TempDir(), "worker.log"))
	require.NoError(t, err)
	cmd.Stdout, cmd.Stderr = log, log
	require.NoError(t, cmd.Start())
	t.Cleanup(func() {
		if cmd.ProcessState == nil {
			assert.NoError(t, cmd.Process.Kill())
			require.Error(t, cmd.Wait())
		}
		if t.Failed() {
			body, err := os.ReadFile(log.Name())
			assert.NoError(t, err)
			t.Log(string(body))
		}
		assert.NoError(t, log.Close())
	})
	client := &http.Client{Timeout: time.Second}
	require.Eventually(t, func() bool {
		response, err := client.Get("http://" + address + "/health")
		if err != nil {
			return false
		}
		assert.NoError(t, response.Body.Close())
		return response.StatusCode == http.StatusOK
	}, 10*time.Second, 50*time.Millisecond)
	return cmd
}

func TestCatalogProcessDeathNeedsManualRestartAtSavedStep(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	address := listener.Addr().String()
	require.NoError(t, listener.Close())
	tickets := make(chan string, 8)
	proxy := httputil.NewSingleHostReverseProxy(&url.URL{Scheme: "http", Host: address})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tickets <- r.Header.Get("Idempotency-Key")
		proxy.ServeHTTP(w, r)
	}))
	defer server.Close()
	api := catalogTestAPI(t, config.CatalogWorker{URL: server.URL, Token: "process-secret"})
	c := api.seedAdminCatalog(t)
	dir := t.TempDir()
	entered, repaired := filepath.Join(dir, "entered"), filepath.Join(dir, "repaired")
	process := startSimpleCatalogProcess(t, address, c.set.GameID, entered, repaired)
	run := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	require.True(t, run.Admitted)
	originalTicket := <-tickets
	require.NotEmpty(t, originalTicket)
	require.Eventually(t, func() bool { _, err := os.Stat(entered); return err == nil }, 5*time.Second, 20*time.Millisecond)
	require.NoError(t, process.Process.Kill())
	require.Error(t, process.Wait())
	saved := catalogView(t, api, c.bearerHeader, run.Run.ID).Selected
	assert.Equal(t, "active", saved.State, "process death must not erase the saved run")
	assert.Equal(t, "host-images", saved.Step)
	require.NoError(t, os.WriteFile(repaired, []byte("fixed"), 0600))
	replacement := startSimpleCatalogProcess(t, address, c.set.GameID, entered, repaired)
	time.Sleep(300 * time.Millisecond)
	assert.Equal(t, "active", catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State, "boot must not resume saved work")
	replay, err := http.NewRequest(http.MethodPost, server.URL+"/internal/catalog-runs/"+run.Run.ID.String()+"/start", nil)
	require.NoError(t, err)
	replay.Header.Set("Authorization", "Bearer process-secret")
	replay.Header.Set("Idempotency-Key", originalTicket)
	response, err := http.DefaultClient.Do(replay)
	require.NoError(t, err)
	assert.Equal(t, http.StatusConflict, response.StatusCode, "process death must not make the old delivery usable")
	require.NoError(t, response.Body.Close())
	ordinary := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs")
	assert.False(t, ordinary.Admitted, "ordinary Start must not dispatch the active crash checkpoint")
	assert.Equal(t, run.Run.ID, ordinary.Run.ID)
	restart := startCatalogRun(t, api, c.bearerHeader, "/admin/catalog-runs/"+run.Run.ID.String()+"/retry")
	assert.True(t, restart.Admitted)
	assert.Equal(t, run.Run.ID, restart.Run.ID)
	require.Eventually(t, func() bool { return catalogView(t, api, c.bearerHeader, run.Run.ID).Selected.State == "success" }, 5*time.Second, 20*time.Millisecond)
	var count int64
	require.NoError(t, api.db.Model(&entity.Series{}).Where("code = ?", "process-marker").Count(&count).Error)
	assert.Equal(t, int64(1), count, "Restart must retain earlier data without rerunning that step")
	require.NoError(t, replacement.Process.Signal(syscall.SIGTERM))
	require.NoError(t, replacement.Wait())
}
