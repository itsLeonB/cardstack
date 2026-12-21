package mapper_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/itsLeonB/cardstack/backend/internal/adapters/ingestion/tcgcollector"
	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/itsLeonB/ungerr"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCatalogSourceFailureKeepsOnlySafeIdentifiers(t *testing.T) {
	for _, tc := range []struct{ name, input, want string }{
		{"source record", "123456", "123456"},
		{"unknown", "", ""},
		{"credential", "Bearer private-secret", ""},
		{"url with query", "https://source.invalid/123?token=private-secret", ""},
		{"multiline", "123\nstack trace: private-secret", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			failure := mapper.ToCatalogSourceFailure("repair-source-record", "Source record repair failed.", tc.input, context.DeadlineExceeded)
			assert.Equal(t, tc.want, failure.RecordID)
			assert.Equal(t, "timeout", failure.Code)
			assert.NotContains(t, failure.Reason, "private-secret")
		})
	}
}

func TestCatalogFailureClassification(t *testing.T) {
	for _, tc := range []struct {
		name, step, severity, reason, action string
		err                                  error
	}{
		{"redacted", entity.CatalogHostImages, "retryable-error", "Operation failed.", "Restart", errors.New("Bearer private-secret\nstack trace: /private/file.go:42")},
		{"timeout", entity.CatalogHostImages, "retryable-error", "The operation timed out.", "does not prove", context.DeadlineExceeded},
		{"access", entity.CatalogHostAssets, "intervention", "Access was denied.", "permissions", ungerr.ForbiddenError("private-secret")},
		{"credentials", entity.CatalogCollectEmbeddings, "intervention", "Credentials were rejected.", "credentials on the server", ungerr.UnauthorizedError("private-secret")},
		{"billing without evidence", entity.CatalogSubmitEmbeddings, "intervention", "Provider acceptance may be unknown.", "duplicate charges", errors.New("private-secret")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			now := time.Now().UTC()
			failures := mapper.ToCatalogFailureReports(entity.CatalogStepReport{Name: tc.step, FinishedAt: &now}, tc.err)
			require.Len(t, failures, 1)
			failure := failures[0]
			assert.Equal(t, tc.severity, failure.Severity)
			assert.Equal(t, tc.reason, failure.Reason)
			assert.Contains(t, failure.Action, tc.action)
			assert.Equal(t, now, failure.RecordedAt)
			assert.Nil(t, failure.AffectedCount)
			assert.Empty(t, failure.Identifiers)
		})
	}
}

func TestCatalogSubmissionFailureUsesAcceptanceEvidence(t *testing.T) {
	for _, tc := range []struct {
		name           string
		summary        dto.SubmitCatalogSummary
		reason, action string
		duplicate      bool
	}{
		{"preparation", dto.SubmitCatalogSummary{Failed: 1}, "Embedding inputs could not be prepared.", "inputs", false},
		{"rejected", dto.SubmitCatalogSummary{Rejected: 1}, "Embedding submission was rejected.", "provider access", false},
		{"unknown", dto.SubmitCatalogSummary{Unknown: 1}, "Provider acceptance may be unknown.", "duplicate charges", true},
		{"accepted not saved", dto.SubmitCatalogSummary{UnsavedJobs: 1}, "The provider accepted a job, but its job ID could not be saved.", "duplicate charges", true},
		{"before submission", dto.SubmitCatalogSummary{}, "Embedding submission did not reach the provider.", "Restart", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			evidence := mapper.ToCatalogSubmissionReport(tc.summary, time.Now())
			// Display wording must not control billing advice.
			for i := range evidence.Counts {
				evidence.Counts[i].Name = "Translated label"
			}
			failures := mapper.ToCatalogFailureReports(entity.CatalogStepReport{Name: entity.CatalogSubmitEmbeddings, Evidence: []entity.CatalogOperationReport{evidence}}, errors.New("private-secret"))
			require.Len(t, failures, 1)
			assert.Equal(t, tc.reason, failures[0].Reason)
			assert.Contains(t, failures[0].Action, tc.action)
			assert.Equal(t, tc.duplicate, strings.Contains(failures[0].Action, "duplicate charges"))
			if tc.summary.Rejected > 0 {
				for _, advice := range []string{"Wait", "quota", "provider access", "inputs", "Restart"} {
					assert.Contains(t, failures[0].Action, advice)
				}
			}
		})
	}
}

func TestCatalogSourceChallengeReport(t *testing.T) {
	cause := fmt.Errorf("private diagnostic detail: %w", &tcgcollector.BlockedSourceError{})
	sourceFailure := mapper.ToCatalogSourceFailure("list-source-records", "Source listing failed.", "", cause)
	assert.Equal(t, "source-blocked", sourceFailure.Code)
	failures := mapper.ToCatalogFailureReports(entity.CatalogStepReport{
		Name: "ingest-asia",
		Outcomes: &entity.CatalogIngestionOutcomes{Sources: []entity.CatalogSourceReport{{
			Source: "tcgcollector", Failures: []entity.CatalogSourceFailure{sourceFailure},
		}}},
	}, nil)
	require.Len(t, failures, 1)
	assert.Equal(t, "intervention", failures[0].Severity)
	assert.Equal(t, "A Source challenge blocked access.", failures[0].Reason)
	assert.Equal(t, "Check Source access and the worker browser before manual Restart. Repeated retries will not resolve a Source challenge.", failures[0].Action)
}

func TestCatalogSourceFailuresKeepDistinctOperations(t *testing.T) {
	failures := mapper.ToCatalogFailureReports(entity.CatalogStepReport{Outcomes: &entity.CatalogIngestionOutcomes{Sources: []entity.CatalogSourceReport{{Source: "pokemon-asia", Failures: []entity.CatalogSourceFailure{
		{Operation: "save-series"}, {Operation: "save-expansion-set"}, {Operation: "resolve-rarity"}, {Operation: "list-rarity-records"},
	}}}}}, nil)
	require.Len(t, failures, 4)
	assert.Equal(t, "save-series", failures[0].Operation)
	assert.Equal(t, "save-expansion-set", failures[1].Operation)
	assert.Equal(t, "resolve-rarity", failures[2].Operation)
	assert.Equal(t, "list-rarity-records", failures[3].Operation)
}
