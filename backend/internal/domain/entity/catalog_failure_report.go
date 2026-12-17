package entity

import "time"

type CatalogFailureReport struct {
	Source        string    `json:"source,omitempty"`
	Operation     string    `json:"operation"`
	Reason        string    `json:"reason"`
	Severity      string    `json:"severity" enum:"warning,retryable-error,intervention"`
	RecordedAt    time.Time `json:"recordedAt"`
	AffectedCount *int      `json:"affectedCount"`
	Unit          string    `json:"unit"`
	Identifiers   []string  `json:"identifiers,omitempty"`
	Impact        string    `json:"impact"`
	Action        string    `json:"action"`
}
