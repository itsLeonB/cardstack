package dto

import (
	"time"
)

// SubmitCatalogRequest scopes one submit run to the Expansion Set with Set as
// its code, or to every card when Set is empty.
type SubmitCatalogRequest struct {
	Set string
}

// SubmitCatalogSummary separates overlapping pre-run snapshots from attempt changes.
// Prepared, Submitted and Failed count images; Batches, Rejected, Unknown and
// UnsavedJobs count jobs. A nil Eligible means selection did not finish.
type SubmitCatalogSummary struct {
	CountsAvailable bool
	Total           int64
	NoImage         int64
	AlreadyEmbedded int64
	InFlight        int64
	Eligible        *int64
	ReusedJobs      int64
	Prepared        int
	Rejected        int
	Unknown         int
	UnsavedJobs     int
	Submitted       int
	Batches         int
	Failed          int
	Elapsed         time.Duration
}

// CollectBatchesSummary reports one collect run over the submitted batches.
// Collected batches had their vectors stored, Running ones are left for a later
// run, and FailedBatches failed at the provider, which makes their cards
// pending again. Embedded counts the vectors stored. Failed counts the cards
// that did not embed and the batches whose check errored; either makes the
// command exit non-zero.
type CollectBatchesSummary struct {
	CompletedJobs   int
	Awaiting        int
	AwaitingUnknown bool
	Invalid         int
	Stale           int
	FailedToSave    int
	NewlyEmbedded   int
	CountsAvailable bool
	CheckAfter      time.Duration
	ProviderRetryAt *time.Time
	Batches         int
	Collected       int
	Running         int
	FailedBatches   int
	Embedded        int
	Failed          int
	Elapsed         time.Duration
}
