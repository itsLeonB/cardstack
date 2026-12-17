package mapper_test

import (
	"context"
	"testing"

	"github.com/itsLeonB/cardstack/backend/internal/domain/mapper"
	"github.com/stretchr/testify/assert"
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
