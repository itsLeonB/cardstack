package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
)

type CatalogRunsHandler struct{ runs service.CatalogRunService }

func NewCatalogRunsHandler(runs service.CatalogRunService) *CatalogRunsHandler {
	return &CatalogRunsHandler{runs}
}

type catalogRunStartInput struct{}
type catalogRunViewInput struct {
	ID      uuid.UUID `query:"run" required:"false"`
	Attempt int       `query:"attempt" required:"false" minimum:"1"`
}
type catalogRunPathInput struct {
	ID uuid.UUID `path:"id"`
}
type catalogRunRetryInput struct {
	ID   uuid.UUID `path:"id"`
	Body *struct {
		PreviewToken             string `json:"previewToken,omitempty"`
		ConfirmUnknownAcceptance bool   `json:"confirmUnknownAcceptance,omitempty"`
	} `required:"false"`
}

func (h *CatalogRunsHandler) start(ctx context.Context, _ catalogRunStartInput) (dto.CatalogRunAdmission, error) {
	return h.runs.Start(ctx)
}
func (h *CatalogRunsHandler) view(ctx context.Context, in catalogRunViewInput) (dto.CatalogRunView, error) {
	return h.runs.View(ctx, dto.CatalogRunLookup{ID: in.ID, Attempt: in.Attempt})
}

func (h *CatalogRunsHandler) previewRestart(ctx context.Context, in catalogRunPathInput) (dto.CatalogRestartPreview, error) {
	return h.runs.PreviewRestart(ctx, dto.CatalogRunLookup{ID: in.ID})
}
func (h *CatalogRunsHandler) retry(ctx context.Context, in catalogRunRetryInput) (dto.CatalogRunAdmission, error) {
	req := dto.CatalogRunLookup{ID: in.ID}
	if in.Body != nil {
		req.PreviewToken, req.ConfirmUnknownAcceptance = in.Body.PreviewToken, in.Body.ConfirmUnknownAcceptance
	}
	return h.runs.Retry(ctx, req)
}

func (h *CatalogRunsHandler) checkWorker(ctx context.Context, in catalogRunPathInput) (dto.CatalogWorkerStatus, error) {
	return h.runs.CheckWorker(ctx, dto.CatalogRunLookup{ID: in.ID})
}

func (h *CatalogRunsHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{
		endpoint.New(endpoint.Endpoint[catalogRunPathInput, dto.CatalogRestartPreview]{OperationID: "preview-catalog-restart", Method: http.MethodGet, Path: "/admin/catalog-runs/{id}/restart-preview", Summary: "Preview current checkpoints, eligible work and provider acceptance risk without dispatch", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.previewRestart}),
		endpoint.New(endpoint.Endpoint[catalogRunPathInput, dto.CatalogWorkerStatus]{OperationID: "check-catalog-worker", Method: http.MethodPost, Path: "/admin/catalog-runs/{id}/worker-status", Summary: "Check worker ownership without dispatching or allowing Restart", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.checkWorker}),
		endpoint.New(endpoint.Endpoint[catalogRunStartInput, dto.CatalogRunAdmission]{OperationID: "start-catalog-run", Method: http.MethodPost, Path: "/admin/catalog-runs", Summary: "Start the catalog commands, or return the active run if the worker is busy", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.start}),
		endpoint.New(endpoint.Endpoint[catalogRunViewInput, dto.CatalogRunView]{OperationID: "get-catalog-run", Method: http.MethodGet, Path: "/admin/catalog-runs", Summary: "Read the active and selected catalog run (latest when run is absent)", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.view}),
		endpoint.New(endpoint.Endpoint[catalogRunRetryInput, dto.CatalogRunAdmission]{OperationID: "retry-catalog-run", Method: http.MethodPost, Path: "/admin/catalog-runs/{id}/retry", Summary: "Restart the same run; reselect unfinished work and keep completed outer steps", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.retry}),
	}
}
