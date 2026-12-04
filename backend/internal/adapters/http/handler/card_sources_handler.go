package handler

import (
	"context"
	"net/http"

	"github.com/google/uuid"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/service"
	"github.com/itsLeonB/cardstack/backend/internal/endpoint"
)

type CardSourcesHandler struct{ sources service.CardIngestionService }

func NewCardSourcesHandler(sources service.CardIngestionService) *CardSourcesHandler {
	return &CardSourcesHandler{sources: sources}
}

type cardSourcesInput struct {
	ExpansionSetID uuid.UUID `query:"expansionSetId" required:"true"`
}

func (h *CardSourcesHandler) list(ctx context.Context, in cardSourcesInput) ([]dto.CardSourceRecord, error) {
	return h.sources.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: in.ExpansionSetID})
}

func (h *CardSourcesHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{endpoint.New(endpoint.Endpoint[cardSourcesInput, []dto.CardSourceRecord]{OperationID: "list-admin-card-source-records", Method: http.MethodGet, Path: "/admin/card-source-records", Summary: "List linked and unresolved source identity evidence in an Expansion Set", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.list})}
}
