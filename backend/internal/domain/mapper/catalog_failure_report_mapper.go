package mapper

import (
	"context"
	"errors"
	"net"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/core/apperr"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/ungerr"
)

// CatalogFailureCode classifies evidence by type, never by parsing an exception that may contain secrets.
func CatalogFailureCode(err error) string {
	if _, ok := errors.AsType[*apperr.CatalogSourceBlockedError](err); ok {
		return "source-blocked"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timeout"
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return "timeout"
	}
	if app, ok := errors.AsType[ungerr.AppError](err); ok {
		switch app.HttpStatus() {
		case http.StatusUnauthorized:
			return "credentials"
		case http.StatusForbidden:
			return "access-denied"
		}
	}
	return "operation-failed"
}

// CatalogOperationError keeps independent run failures distinct from Source evidence.
type CatalogOperationError struct {
	Operation string
	Err       error
}

func (e *CatalogOperationError) Error() string { return e.Err.Error() }
func (e *CatalogOperationError) Unwrap() error { return e.Err }

var catalogReportIdentifier = regexp.MustCompile(`^[0-9]{1,20}$`)

func ToCatalogSourceFailure(operation, reason, recordID string, cause error) entity.CatalogSourceFailure {
	if !catalogReportIdentifier.MatchString(recordID) {
		recordID = ""
	}
	return entity.CatalogSourceFailure{Operation: operation, Reason: reason, RecordID: recordID, Code: CatalogFailureCode(cause)}
}

func ToCatalogFailureReports(step entity.CatalogStepReport, err error) []entity.CatalogFailureReport {
	var groups []entity.CatalogFailureReport
	recordedAt := time.Time{}
	if step.FinishedAt != nil {
		recordedAt = *step.FinishedAt
	}
	add := func(source, operation, code, id string, count *int, unit, impact string) {
		failure := entity.CatalogFailureReport{Source: source, Operation: operation, RecordedAt: recordedAt, AffectedCount: count, Unit: unit, Impact: impact, Severity: "retryable-error", Reason: "Operation failed.", Action: "Check worker status and the service, then use manual Restart. Completed writes are kept; Restart reselects unfinished work."}
		switch code {
		case "source-blocked":
			failure.Severity, failure.Reason, failure.Action = "intervention", "A Source challenge blocked access.", "Check Source access and the worker browser before manual Restart. Repeated retries will not resolve a Source challenge."
		case "timeout":
			failure.Reason = "The operation timed out."
			failure.Action = "Check worker status and service availability before manual Restart. A timeout does not prove the remote operation stopped."
		case "access-denied":
			failure.Severity, failure.Reason, failure.Action = "intervention", "Access was denied.", "Fix access permissions before manual Restart. Repeated retries will not fix access."
		case "credentials":
			failure.Severity, failure.Reason, failure.Action = "intervention", "Credentials were rejected.", "Check the service credentials on the server before manual Restart. Never copy credentials into a report."
		case "unknown-acceptance":
			failure.Severity, failure.Reason, failure.Action = "intervention", "Provider acceptance may be unknown.", "Check provider jobs before Restart. Manual Restart may create another billable job and duplicate charges. Known jobs are reused; confirm uncertain acceptance before resubmitting."
		case "accepted-job-unsaved":
			failure.Severity, failure.Reason, failure.Action = "intervention", "The provider accepted a job, but its job ID could not be saved.", "Check provider jobs before Restart. Another submission may create duplicate charges; recover the accepted job before resubmitting."
		case "rejected-submission":
			failure.Severity, failure.Reason, failure.Action = "intervention", "Embedding submission was rejected.", "Wait for quota to reset or increase quota, or fix provider access or inputs before manual Restart. Known provider jobs are reused."
		case "preparation-failed":
			failure.Reason, failure.Action = "Embedding inputs could not be prepared.", "Check image inputs before manual Restart. Failed preparations did not create provider jobs; known jobs are reused."
		case "submission-not-sent":
			failure.Reason, failure.Action = "Embedding submission did not reach the provider.", "Check worker status and inputs before manual Restart. Known provider jobs are reused."
		case "missing-images":
			failure.Severity, failure.Reason, failure.Action = "warning", "Source images are unavailable.", "Check source image availability. Missing images alone do not require Restart."
		case "invalid-images":
			failure.Severity, failure.Reason, failure.Action = "warning", "Source images are invalid.", "Check the source images. Invalid images alone do not require Restart."
		case "reviews":
			failure.Severity, failure.Reason, failure.Action = "warning", "Card Source Records need review.", "Open Review Card Matches. Pending reviews alone do not require Restart."
		}
		known := catalogReportIdentifier.MatchString(id)
		for i := range groups {
			group := &groups[i]
			if group.Source == source && group.Operation == operation && group.Reason == failure.Reason {
				if known && !slices.Contains(group.Identifiers, id) {
					group.Identifiers = append(group.Identifiers, id)
				}
				// A listing failure or an unsafe identifier leaves the total unknown.
				if !known {
					group.AffectedCount = nil
				} else if group.AffectedCount != nil {
					group.AffectedCount = new(len(group.Identifiers))
				}
				return
			}
		}
		if known {
			failure.Identifiers, failure.AffectedCount = []string{id}, new(1)
		}
		groups = append(groups, failure)
	}
	if step.Outcomes != nil {
		for _, source := range step.Outcomes.Sources {
			if source.Source != "pokemon-asia" && source.Source != "tcgcollector" {
				continue
			}
			for _, failure := range source.Failures {
				operation := failure.Operation
				switch operation {
				case "save-series", "save-expansion-set", "resolve-rarity", "list-rarity-records", "discover-source", "repair-source-record", "save-source-record", "compare-source-image", "list-expansion-sets", "list-source-records", "fetch-source-detail", "process-source-record", "parse-source-record":
				default:
					operation = "process-source"
				}
				impact := "Completed writes and review decisions were kept. Affected source records remain unfinished."
				if operation == "discover-source" || operation == "list-expansion-sets" || operation == "list-source-records" || operation == "fetch-source-detail" {
					impact = "Discovery is incomplete. New Cards are blocked; completed observations and repairs are kept."
				}
				add(source.Source, operation, failure.Code, failure.RecordID, nil, "Card Source Records", impact)
			}
		}
	}
	var addOperations func(error)
	addOperations = func(cause error) {
		switch cause := cause.(type) {
		case *CatalogOperationError:
			if joined, ok := cause.Err.(interface{ Unwrap() []error }); ok {
				for _, child := range joined.Unwrap() {
					addOperations(&CatalogOperationError{Operation: cause.Operation, Err: child})
				}
				return
			}
			operation := cause.Operation
			switch operation {
			case "list-source-records", "count-unhosted-cards", "repair-card-images":
			default:
				operation = step.Name
			}
			add("", operation, CatalogFailureCode(cause.Err), "", nil, "items", "Completed writes were kept. Some work may remain unfinished; the affected count is unknown.")
		case interface{ Unwrap() []error }:
			for _, child := range cause.Unwrap() {
				addOperations(child)
			}
		case interface{ Unwrap() error }:
			addOperations(cause.Unwrap())
		}
	}
	addOperations(err)
	if err != nil && len(groups) == 0 {
		code := CatalogFailureCode(err)
		if step.Name == entity.CatalogSubmitEmbeddings {
			code = "unknown-acceptance"
			for _, operation := range step.Evidence {
				if operation.Name == "submit-embedding-inputs" {
					code = operation.FailureCode
					if code == "" {
						code = "submission-not-sent"
					}
					break
				}
			}
		}
		add("", step.Name, code, "", nil, "items", "Completed writes were kept. Some work may remain unfinished; the affected count is unknown.")
	}
	if step.Outcomes != nil {
		for _, warning := range []struct {
			code  string
			count int
		}{{"missing-images", step.Outcomes.MissingSourceImages}, {"invalid-images", step.Outcomes.InvalidSourceImages}, {"reviews", step.Outcomes.PendingReview}} {
			if warning.count > 0 {
				add("", step.Name, warning.code, "", new(warning.count), "Card Source Records", "These records remain unfinished. This is not a count of failed Cards.")
			}
		}
	}
	return groups
}
