# 03: Ingest Pokémon Asia with the agreed Source rules

**What to build:** An Admin-started catalog run discovers and ingests Pokémon Asia content before hosting work. It fills missing records and replaces matching TCG Collector content while preserving Admin metadata, stable identities, visibility and useful logos. Admin can see successes, skips, warnings and source conflicts in the same run.

**Blocked by:** 02 — Run missing-card-image hosting from Admin.

**Status:** resolved

### Source behavior

- [x] Integrate Asia discovery and ingestion as durable work with stage/item outcomes visible in Admin. Preserve existing source pacing and retryable-error handling without multiplying the agreed five-attempt budget through nested retry loops.
- [x] Insert missing Asia content, but skip metadata updates to existing Asia-owned records. Still make source-image information available for the later freshness stage; skipping metadata must not suppress image checks.
- [x] Replace safely matched Collector-owned Card and Expansion Set content with Asia content in place. Retain creator provenance and record Asia as the last metadata updater when takeover succeeds.
- [x] Preserve record IDs, identity fields, relationships, Published settings and useful Collector-only logos. Do not delete records because an upstream source lacks them, or delete/recreate records to implement takeover.
- [x] Protect Admin metadata and image ownership. This slice must not overwrite an Admin photo merely because an Asia image differs; source-image replacement follows the separate image-version policy.

### Identity and independent work

- [x] Reuse established Expansion Set code aliases and Card-number matching. Do not match translated names or guess a destructive match for known textual-number or special-card exceptions; surface an actionable conflict instead.
- [x] Recheck ownership before applying a delayed mutation or retry so an Admin edit made during the run survives. Update shared ingestion writes so the existing manual ingestion entry point follows the same Source policy and active-workflow protections.
- [x] Let available catalog data proceed to supported asset work even when some Asia items fail. Preserve successful inserts and takeovers; do not make all images wait for every Asia item to succeed.

### Verification

- [x] Extend the primary real-Postgres feature harness with controlled Asia input. Cover insertion, skipped Asia metadata, Collector takeover, protected Admin content, preserved references/Published/logo, and an ambiguous identity that changes nothing destructively.
- [x] Prove visible Admin counts and conflicts describe persisted outcomes, and that failed-only retry neither repeats completed takeovers nor overwrites a later Admin edit.
- [x] Keep existing parsing and command behavior outside the specified Source changes. Update the domain decision record to distinguish the new policy from the original no-cross-source-overwrite rule.

## Answer

Implemented durable Asia discovery and ingestion with the agreed Source rules. Both workflow and manual ingestion use locked, in-place writes. Takeover preserves identities, references, provenance, Published, photos and useful logos; Asia/Admin metadata stays unchanged, while source-image observations remain available. Known text/special-number conflicts make no destructive change. Failed-only retry and process recovery retain completed work and later Admin edits.

The real Admin API/worker/Postgres harness and actual Admin route test pass. Full backend and Admin gates pass after checking the latest integration tip; the user-app consumer typecheck passes. Acceptance, commands, failures, normalized receipts and limits (report removed). No fallback, other-asset stage, freshness policy or embedding flow was added. Parent owns merge and cleanup.
