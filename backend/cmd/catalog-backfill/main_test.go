package main

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/itsLeonB/ungerr"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRunRefusesNonComposeTargetsBeforeOpeningManifest(t *testing.T) {
	for _, tc := range []struct{ name, key, value string }{
		{"remote database", "DB_HOST", "production.example.com"},
		{"other database", "DB_NAME", "production"},
		{"other user", "DB_USER", "postgres"},
		{"other port", "DB_PORT", "5433"},
		{"production process", "APP_ENV", "production"},
		{"Railway process", "RAILWAY_ENVIRONMENT_NAME", "preview"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for key, value := range map[string]string{"DB_HOST": "db", "DB_PORT": "5432", "DB_USER": "cardstack", "DB_PASSWORD": "cardstack", "DB_NAME": "cardstack", "APP_ENV": "", "RAILWAY_ENVIRONMENT_NAME": ""} {
				t.Setenv(key, value)
			}
			t.Setenv(tc.key, tc.value)
			var output bytes.Buffer
			err := run(t.Context(), "does-not-exist.json", true, &output)
			require.Error(t, err)
			var app ungerr.AppError
			require.ErrorAs(t, err, &app)
			assert.Equal(t, http.StatusUnprocessableEntity, app.HttpStatus())
			assert.Empty(t, output.String())
		})
	}
}
