// Command genspec boots just enough of the Huma API (no port bound, no DB
// connection) to dump its OpenAPI spec to backend/openapi.json. Frontend's
// orval config reads that committed file, so this is what bridges the two
// components' CI without either depending on the other at build/test time.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"

	"github.com/danielgtaylor/huma/v2/adapters/humagin"
	"github.com/gin-gonic/gin"
	httpapi "github.com/itsLeonB/cardstack/backend/internal/adapters/http/huma"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/ratelimit"
	"github.com/itsLeonB/cardstack/backend/internal/adapters/http/routes"
	"github.com/itsLeonB/cardstack/backend/internal/provider"
)

const outputPath = "openapi.json"

func main() {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	api := humagin.New(router, httpapi.NewConfig())

	// nil and empty limits are safe here: genspec only registers routes to dump
	// the OpenAPI spec, it never serves a request, so the verifier, services
	// and limiters are stored in the route closures but never actually called.
	// The admin routes exist only when an Admin is configured, so a placeholder
	// puts them in the spec; the address is never compared against anything.
	if err := routes.RegisterRoutes(api, provider.ProvideServices(nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil, nil), ratelimit.Limits{}, []string{"admin@example.invalid"}); err != nil {
		fmt.Fprintln(os.Stderr, "error registering routes:", err)
		os.Exit(1)
	}

	spec, err := api.OpenAPI().MarshalJSON()
	if err != nil {
		fmt.Fprintln(os.Stderr, "error marshaling OpenAPI spec:", err)
		os.Exit(1)
	}

	var pretty bytes.Buffer
	if err := json.Indent(&pretty, spec, "", "  "); err != nil {
		fmt.Fprintln(os.Stderr, "error formatting OpenAPI spec:", err)
		os.Exit(1)
	}
	pretty.WriteByte('\n')

	if err := os.WriteFile(outputPath, pretty.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "error writing openapi.json:", err)
		os.Exit(1)
	}

	fmt.Printf("wrote %s\n", outputPath)
}
