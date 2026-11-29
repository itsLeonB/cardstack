# 07: Submit embedding batches with uncertainty review

**What to build:** Ready Card images enter paid embedding batches through the workflow. Admin can inspect known provider jobs and resolve uncertain submissions deliberately. A lost response cannot trigger another paid submission through ordinary retry, another workflow, or an existing manual command.

**Blocked by:** 06 — Refresh changed card images safely.

**Status:** ready-for-agent

### Submission and durable guards

- [ ] Select eligible current image versions for the configured model and source, excluding completed embeddings, outstanding jobs and unresolved uncertain submissions. Keep the existing model, dimensions, normalization and bounded batch behavior.
- [ ] Persist submission intent, item/version manifest and a stable correlation name before the provider call. Persist a returned job ID and its item mapping as soon as possible, reusing existing valid batch persistence.
- [ ] After a lost response or crash where acceptance is possible, persist or recover an uncertain outcome rather than definitely failed. Retain uploaded input while acceptance is uncertain; do not delete it solely because create returned an ambiguous error.
- [ ] Preserve uncertainty guards across worker restart, finished-with-issues runs, new whole-catalog starts and ordinary Retry failed. Do not infer safe resubmission from an empty best-effort lookup result or promise display-name uniqueness.
- [ ] Continue unrelated work. Show known submitted jobs and uncertain items separately in Admin with safe details and no embedding inputs or secrets.

### Explicit Admin resolution

- [ ] Try best-effort reconciliation, without treating it as provider-side idempotency. Allow an Admin to confirm the original provider job or explicitly approve another submission after a clear possible-duplicate-charge warning.
- [ ] Keep that approval distinct from Retry failed. Scope the decision to the applicable submission and current eligibility; duplicate requests must not approve multiple new submissions.
- [ ] An approved known job becomes collectible through the existing batch representation. Actual automatic polling/collection belongs to the next ticket; this slice must not mark submitted work as embedded or scan-ready.
- [ ] Apply the same intent, active-workflow and uncertainty protections to the manual embedding entry point. A legacy caller must not bypass a guard stored by the workflow.

### Verification

- [ ] Use the Admin API, real worker/Postgres and controlled batch provider to cover known success, rejection before acceptance, possible acceptance plus lost response, restart, input retention, and unrelated progress.
- [ ] Prove no resubmission through new runs, ordinary retries or legacy submission while uncertainty remains. Cover explicit approval and known-job confirmation without repeating the underlying charge decision on duplicate requests.
- [ ] Add distinct Admin UI proof for the uncertainty warning and approval flow. Use primary-source API limits from the research; no paid live call is required for acceptance.
