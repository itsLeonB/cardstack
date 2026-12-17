package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ungerr"
)

func (s *catalogRunService) PreviewRestart(ctx context.Context, req dto.CatalogRunLookup) (dto.CatalogRestartPreview, error) {
	run, err := s.getRun(ctx, req.ID)
	if err != nil {
		return dto.CatalogRestartPreview{}, err
	}
	return s.restartPreview(ctx, run)
}

func (s *catalogRunService) restartPreview(ctx context.Context, run entity.CatalogRun) (dto.CatalogRestartPreview, error) {
	steps := []string{entity.CatalogIngest, entity.CatalogHostImages, entity.CatalogHostAssets, entity.CatalogSubmitEmbeddings, entity.CatalogCollectEmbeddings}
	start := slices.Index(steps, run.Step)
	if run.Step == "ingest-collector" {
		start = 0
	}
	if start < 0 || run.State == "success" {
		return dto.CatalogRestartPreview{}, ungerr.ConflictError("Catalog run cannot restart")
	}
	work, err := s.runs.RestartWork(ctx, s.model)
	if err != nil {
		return dto.CatalogRestartPreview{}, err
	}
	out := dto.CatalogRestartPreview{Step: run.Step, Retained: slices.Clone(steps[:start]), Repeated: slices.Clone(steps[start:]), Work: work, KnownJobs: work.KnownJobs}
	out.RequiresConfirmation = start <= 3 && len(work.UnknownSubmissions) > 0
	encoded, err := json.Marshal(struct {
		RunID      string
		DispatchID string
		Attempt    int
		State      string
		Preview    dto.CatalogRestartPreview
	}{run.ID.String(), run.DispatchID.String(), run.AttemptNumber, run.State, out})
	if err != nil {
		return out, ungerr.Wrap(err, "encoding Restart preview")
	}
	out.Token = fmt.Sprintf("%x", sha256.Sum256(encoded))
	return out, nil
}
