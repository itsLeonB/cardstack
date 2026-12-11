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
	ezerolog "github.com/itsLeonB/ezutil/v2/zerolog"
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
	logger.Global = ezerolog.NewZerologAdapter(os.Stderr)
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
			logger.Error(ungerr.Wrap(err, "closing backfill manifest"))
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
	var image config.Image
	if err := envconfig.Process(image.Prefix(), &image); err != nil {
		return ungerr.Wrap(err, "reading preview image configuration")
	}
	config.Global = &config.Config{DB: dbConfig, Image: image}
	ds, cleanup, err := provider.ProvideDataSource()
	if err != nil {
		return err
	}
	defer cleanup()
	ingestion := provider.ProvideCardIngestionService(ds, nil, provider.ProvideImageHost())
	operation := ingestion.PreviewBackfill
	if apply {
		operation = ingestion.ApplyBackfill
	}
	logger.Infof("Processing %d source links and %d merge previews", len(plan.Backfill.Links), len(plan.Merges))
	backfill, err := operation(ctx, plan.Backfill)
	if err != nil {
		return err
	}
	merges := make([]dto.CardMergePreview, 0, len(plan.Merges))
	merge := provider.ProvideCardMergeService(ds, provider.ProvideImageHost())
	for index, pair := range plan.Merges {
		result, err := merge.Preview(ctx, pair)
		if err != nil {
			return err
		}
		merges = append(merges, result)
		logger.Infof("[%d/%d] merge preview: %d blockers", index+1, len(plan.Merges), len(result.BlockedReasons))
	}
	if err := json.NewEncoder(output).Encode(struct {
		Backfill dto.CardBackfillPreview `json:"backfill"`
		Merges   []dto.CardMergePreview  `json:"merges"`
	}{backfill, merges}); err != nil {
		return ungerr.Wrap(err, "writing backfill preview")
	}
	counts := map[string]int{}
	for _, item := range backfill.Items {
		counts[item.State]++
	}
	logger.Infof("Finished: %d ready, %d held, %d already linked, %d merge previews; backfill applied=%t", counts["ready"], counts["held"], counts["linked"], len(merges), apply)
	return nil
}
