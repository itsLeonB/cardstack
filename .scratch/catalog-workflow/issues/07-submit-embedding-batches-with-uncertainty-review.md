# 07: Submit embedding batches with uncertainty review

**What to build:** Ready Card images enter paid embedding batches through the workflow. Admin can inspect known provider jobs and resolve uncertain submissions deliberately. A lost response cannot trigger another paid submission through ordinary retry, another workflow, or an existing manual command.

**Blocked by:** 06 — Refresh changed card images safely.

**Status:** resolved

### Submission and durable guards

- [x] Select eligible current image versions for the configured model and source, excluding completed embeddings, outstanding jobs and unresolved uncertain submissions. Keep the existing model, dimensions, normalization and bounded batch behavior.
- [x] Persist submission intent, item/version manifest and a stable correlation name before the provider call. Persist a returned job ID and its item mapping as soon as possible, reusing existing valid batch persistence.
- [x] After a lost response or crash where acceptance is possible, persist or recover an uncertain outcome rather than definitely failed. Retain uploaded input while acceptance is uncertain; do not delete it solely because create returned an ambiguous error.
- [x] Preserve uncertainty guards across worker restart, finished-with-issues runs, new whole-catalog starts and ordinary Retry failed. Do not infer safe resubmission from an empty best-effort lookup result or promise display-name uniqueness.
- [x] Continue unrelated work. Show known submitted jobs and uncertain items separately in Admin with safe details and no embedding inputs or secrets.

### Explicit Admin resolution

- [x] Try best-effort reconciliation, without treating it as provider-side idempotency. Allow an Admin to confirm the original provider job or explicitly approve another submission after a clear possible-duplicate-charge warning.
- [x] Keep that approval distinct from Retry failed. Scope the decision to the applicable submission and current eligibility; duplicate requests must not approve multiple new submissions.
- [x] An approved known job becomes collectible through the existing batch representation. Actual automatic polling/collection belongs to the next ticket; this slice must not mark submitted work as embedded or scan-ready.
- [x] Apply the same intent, active-workflow and uncertainty protections to the manual embedding entry point. A legacy caller must not bypass a guard stored by the workflow.

### Verification

- [x] Use the Admin API, real worker/Postgres and controlled batch provider to cover known success, rejection before acceptance, possible acceptance plus lost response, restart, input retention, and unrelated progress.
- [x] Prove no resubmission through new runs, ordinary retries or legacy submission while uncertainty remains. Cover explicit approval and known-job confirmation without repeating the underlying charge decision on duplicate requests.
- [x] Add distinct Admin UI proof for the uncertainty warning and approval flow. Use primary-source API limits from the research; no paid live call is required for acceptance.

## Answer

Resolved on the combined 01–07 source after merging integration `d1e09a5a76a23c2aa1e720745e460a0a4da88754`. Shared worker/manual intent and uncertainty guards, current eligibility, one explicit duplicate approval and original-job confirmation now pass the real Admin API/worker/Postgres checks. Full backend/Admin gates, consumer typecheck, generators and YAML/whitespace checks pass. Acceptance, exact commands, repaired failures and limits (report removed). Submitted jobs remain unembedded and collectible; automatic polling/collection belongs to ticket 08.

## Comments

Final review found manual approval could pay for unrelated Cards and manual uncertainty could stay hidden before any run. The repair now saves a fixed original-submission reference through stale restoration and Retry, and exposes safe outstanding review without a fake run. Current/stale manual cases and the actual Admin route pass. Both review axes, repair response, commands and limits (report removed). Parent fresh recheck and cleanup remain pending; production approval remains absent.
