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
	ExpansionSetID uuid.UUID `query:"expansionSetId" doc:"Omit to list source evidence across all current Expansion Sets."`
}

func (h *CardSourcesHandler) list(ctx context.Context, in cardSourcesInput) ([]dto.CardSourceRecord, error) {
	return h.sources.ListSources(ctx, dto.CardSourceListRequest{ExpansionSetID: in.ExpansionSetID})
}

type cardReviewsInput struct {
	ExpansionSetID uuid.UUID `query:"expansionSetId"`
	View           string    `query:"view" default:"pending" enum:"pending,saved"`
	Reason         string    `query:"reason"`
	Page           int       `query:"page" default:"1" minimum:"1"`
	Limit          int       `query:"limit" default:"20" minimum:"1" maximum:"100"`
}

func (h *CardSourcesHandler) reviews(ctx context.Context, in cardReviewsInput) ([]dto.CardSourceRecord, dto.CardReviewMeta, error) {
	return h.sources.ListReviews(ctx, dto.CardReviewListRequest{ExpansionSetID: in.ExpansionSetID, View: in.View, Reason: in.Reason, Page: in.Page, Limit: in.Limit})
}

type resolveCardSourceInput struct {
	ID   uuid.UUID `path:"id"`
	Body struct {
		ExpansionSetID uuid.UUID  `json:"expansionSetId" required:"true"`
		Decision       string     `json:"decision" required:"true" enum:"same,different,pending,reopen"`
		CardID         *uuid.UUID `json:"cardId,omitempty"`
		ReviewVersion  string     `json:"reviewVersion" required:"true" minLength:"1"`
	}
}

func (h *CardSourcesHandler) resolve(ctx context.Context, in resolveCardSourceInput) (dto.CardSourceRecord, error) {
	return h.sources.Resolve(ctx, dto.CardSourceResolution{ID: in.ID, ExpansionSetID: in.Body.ExpansionSetID, Decision: in.Body.Decision, CardID: in.Body.CardID, ReviewVersion: in.Body.ReviewVersion})
}

type previewCardReviewsInput struct {
	Body struct {
		ExpansionSetID uuid.UUID `json:"expansionSetId" required:"true"`
		Decision       string    `json:"decision" required:"true" enum:"same,different"`
	}
}

type resolveCardReviewsInput struct {
	Body struct {
		ExpansionSetID uuid.UUID `json:"expansionSetId" required:"true"`
		Decision       string    `json:"decision" required:"true" enum:"same,different"`
		Version        string    `json:"version" required:"true" minLength:"1"`
	}
}

func (h *CardSourcesHandler) previewReviews(ctx context.Context, in previewCardReviewsInput) (dto.CardReviewBatchPreview, error) {
	return h.sources.PreviewReviews(ctx, dto.CardReviewBatchRequest{ExpansionSetID: in.Body.ExpansionSetID, Decision: in.Body.Decision})
}

func (h *CardSourcesHandler) resolveReviews(ctx context.Context, in resolveCardReviewsInput) (dto.CardReviewBatchResult, error) {
	return h.sources.ResolveReviews(ctx, dto.CardReviewBatchRequest{ExpansionSetID: in.Body.ExpansionSetID, Decision: in.Body.Decision, Version: in.Body.Version})
}

func (h *CardSourcesHandler) Routes() []endpoint.Registrable {
	return []endpoint.Registrable{endpoint.New(endpoint.Endpoint[previewCardReviewsInput, dto.CardReviewBatchPreview]{OperationID: "preview-admin-card-match-reviews", Method: http.MethodPost, Path: "/admin/card-match-reviews/preview", Summary: "Preview all pending Card Match Reviews in one Expansion Set", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.previewReviews}), endpoint.New(endpoint.Endpoint[resolveCardReviewsInput, dto.CardReviewBatchResult]{OperationID: "resolve-admin-card-match-reviews", Method: http.MethodPost, Path: "/admin/card-match-reviews/resolve", Summary: "Resolve a confirmed set-wide Card Match Review snapshot atomically", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.resolveReviews}), endpoint.NewWithMeta(endpoint.EndpointWithMeta[cardReviewsInput, []dto.CardSourceRecord, dto.CardReviewMeta]{OperationID: "list-admin-card-match-reviews", Method: http.MethodGet, Path: "/admin/card-match-reviews", Summary: "Page Card Match Reviews with full queue counts and complete set evidence", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.reviews}), endpoint.New(endpoint.Endpoint[resolveCardSourceInput, dto.CardSourceRecord]{OperationID: "resolve-admin-card-source-record", Method: http.MethodPost, Path: "/admin/card-source-records/{id}/resolve", Summary: "Resolve current source evidence as same Card, different Card or pending; existing Cards require a guarded Card Merge", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.resolve}), endpoint.New(endpoint.Endpoint[cardSourcesInput, []dto.CardSourceRecord]{OperationID: "list-admin-card-source-records", Method: http.MethodGet, Path: "/admin/card-source-records", Summary: "List linked and unresolved source identity evidence across all current Expansion Sets or one set", Tags: []string{"admin"}, SuccessCode: http.StatusOK, Secured: true, HandlerFunc: h.list})}
}
