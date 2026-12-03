package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestWorkerRefusesUnsafeStartup(t *testing.T) {
	binary := filepath.Join(t.TempDir(), "catalog-worker")
	build := exec.Command("go", "build", "-o", binary, ".")
	output, err := build.CombinedOutput()
	require.NoError(t, err, "%s", output)
	for _, tc := range []struct {
		name, key, value, message string
	}{
		{"preview worker", "APP_ENV", "preview", "catalog worker is disabled in preview"},
		{"production TLS", "RAILWAY_ENVIRONMENT_NAME", "production", "PGSSLMODE=verify-full"},
		{"pooled app database", "DB_HOST", "ep-fixture-pooler.example.test", "session connections"},
		{"pooler host without suffix", "DB_HOST", "ep-fixture-pooler", "session connections"},
		{"uppercase pooler host", "DB_HOST", "EP-FIXTURE-POOLER.EXAMPLE.TEST", "session connections"},
		{"missing worker token", "CATALOG_WORKER_TOKEN", "", "CATALOG_WORKER_TOKEN"},
		{"missing bucket", "R2_BUCKET", "", "R2 must be configured"},
		{"missing model key", "GEMINI_API_KEY", "", "GEMINI_API_KEY"},
		{"missing image origin", "IMAGE_BASE_URL", "", "IMAGE_BASE_URL"},
		{"missing display", "DISPLAY", "", "DISPLAY"},
		{"unwritable profile", "XDG_CACHE_HOME", binary, "Collector cache"},
		{"missing image tool", "PATH", "", "vips"},
		{"unusable browser", "DISPLAY", ":98765", "starting Collector browser"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := map[string]string{
				"CATALOG_WORKER_TOKEN": "private-value", "PATH": os.Getenv("PATH"), "HOME": t.TempDir(), "XDG_CACHE_HOME": t.TempDir(),
				"DB_HOST": "localhost", "DB_PORT": "5432", "DB_USER": "fixture", "DB_PASSWORD": "private-value", "DB_NAME": "fixture",
				"APP_ENV": "production", "R2_ACCOUNT_ID": "fixture", "R2_ACCESS_KEY_ID": "private-value", "R2_SECRET_ACCESS_KEY": "private-value", "R2_BUCKET": "fixture",
				"GEMINI_API_KEY": "private-value", "IMAGE_BASE_URL": "https://fixture.invalid", "DISPLAY": ":99",
			}
			env[tc.key] = tc.value
			cmd := exec.Command(binary)
			cmd.Dir = t.TempDir()
			for key, value := range env {
				cmd.Env = append(cmd.Env, key+"="+value)
			}
			output, err := cmd.CombinedOutput()
			require.Error(t, err)
			assert.Contains(t, string(output), tc.message)
			assert.NotContains(t, strings.ToLower(string(output)), "private-value", "startup errors must not print credentials")
		})
	}
}
