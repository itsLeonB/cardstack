// Command catalog-backfill previews legacy source links and duplicate cleanup on compose data only.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"os"

	"github.com/itsLeonB/cardstack/backend/internal/core/config"
	"github.com/itsLeonB/cardstack/backend/internal/core/logger"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/provider"
	"github.com/itsLeonB/ungerr"
	"github.com/kelseyhightower/envconfig"
)

type manifest struct {
	Backfill dto.CardBackfillRequest `json:"backfill"`
	Merges   []dto.CardMergeRequest  `json:"merges"`
}

func main() {
	path := flag.String("manifest", "", "JSON evidence manifest; previews by default")
	apply := flag.Bool("apply-backfill", false, "apply ready links using the manifest's previewVersion, on compose only")
	flag.Parse()
	logger.Init("CatalogBackfill")
	if err := run(context.Background(), *path, *apply, os.Stdout); err != nil {
		logger.Fatal(err)
	}
}

func run(ctx context.Context, path string, apply bool, output io.Writer) error {
	var dbConfig config.DB
	if err := envconfig.Process(dbConfig.Prefix(), &dbConfig); err != nil {
		return ungerr.Wrap(err, "reading compose database configuration")
	}
	// No production override: a future live procedure requires separate approval and tooling.
	if dbConfig.Host != "db" || dbConfig.Port != "5432" || dbConfig.Name != "cardstack" || dbConfig.User != "cardstack" || os.Getenv("RAILWAY_ENVIRONMENT_NAME") != "" || os.Getenv("APP_ENV") == "production" {
		return ungerr.ValidationError("catalog-backfill only runs against the local compose database")
	}
	body, err := os.Open(path)
	if err != nil {
		return ungerr.Wrap(err, "opening backfill manifest")
	}
	defer func() {
		if err := body.Close(); err != nil {
			logger.Error(err)
		}
	}()
	var plan manifest
	decoder := json.NewDecoder(io.LimitReader(body, 4<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&plan); err != nil {
		return ungerr.Wrap(err, "decoding backfill manifest")
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return ungerr.ValidationError("Backfill manifest must contain one JSON object")
	}
	config.Global = &config.Config{DB: dbConfig}
	ds, cleanup, err := provider.ProvideDataSource()
	if err != nil {
		return err
	}
	defer cleanup()
	ingestion := provider.ProvideCardIngestionService(ds, nil)
	preview := ingestion.PreviewBackfill
	if apply {
		preview = ingestion.ApplyBackfill
	}
	backfill, err := preview(ctx, plan.Backfill)
	if err != nil {
		return err
	}
	merges := make([]dto.CardMergePreview, 0, len(plan.Merges))
	merge := provider.ProvideCardMergeService(ds, provider.ProvideImageHost())
	for _, pair := range plan.Merges {
		result, err := merge.Preview(ctx, pair)
		if err != nil {
			return err
		}
		merges = append(merges, result)
	}
	if err := json.NewEncoder(output).Encode(struct {
		Backfill dto.CardBackfillPreview `json:"backfill"`
		Merges   []dto.CardMergePreview  `json:"merges"`
	}{backfill, merges}); err != nil {
		return ungerr.Wrap(err, "writing backfill preview")
	}
	return nil
}
