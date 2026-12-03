# 01: Validate DBOS OSS recovery and worker hosting

**What to build:** A small, repeatable validation that shows whether one automatically restarted Go worker can run the catalog workflow on Postgres without a required subscription. Demonstrate saved progress, provider waits, partial failures, and a safe workflow-code upgrade before adopting an engine.

**Blocked by:** None (can start immediately).

**Status:** resolved

**Gate:** Resolved under the explicit [accepted limits](../spec.md#accepted-validation-limits), not an unconditional guarantee pass. Cookie persistence still fails and exact saved-wait deadline proof remains incomplete. Remaining local checks pass; ticket 02 can start. See current evidence and retained history (report removed).

### Recovery and compatibility

- [x] Record the exact DBOS OSS release and verify compatibility with the repo's Go version, Postgres connection mode, schema permissions, and accepted single-worker operating model. Identify any paid feature the proposed design would require rather than silently enabling it.
- [x] Run a real worker against real Postgres in the shared compose environment. Active-work restart retains completed work and resumes unfinished work. Recovery near a provider wait also completes; exact saved-timer/deadline proof remains an explicitly accepted limit, not a passed guarantee.
- [x] Combine a failed item with successful items and prove independent progress. Use controlled external responses, not a mocked workflow engine or database.
- [x] Demonstrate a safe upgrade with an open workflow, including the applicable version-matching or patching rules. The method must support adding catalog stages without abandoning old work or relying on a commercial upgrade feature.
- [x] Control a mock provider acceptance followed by a lost response or process death. Show why this remains uncertain and document how the feature will require review rather than claiming exactly-once remote effects.

### Hosting and evidence

- [x] Start the existing public browser against recorded normal-page and genuine-challenge fixtures in the isolated runtime. Actual vips conversion and writable profile-volume storage across container recreation pass. Cookie persistence remains an explicitly accepted limit; volume bytes are not cookie proof. No live scraping or challenge evasion.
- [x] Keep the evaluation isolated from product adoption. Do not wire a production workflow, change live runtime settings, introduce a paid dependency, or replace the current commands as part of this ticket.
- [x] Publish repeatable commands, observed results, deployment requirements, the recommended upgrade method, cleanup steps, and limits. Use committed isolated fixtures that the worker's own database connections can observe.
- [x] Report failed guarantees accurately. The user explicitly accepted the cookie and saved-wait proof limits; no other required guarantee failed in the final run. Keep the prior failures below. Do not substitute another engine or build a custom one without approval.

## Historical answer: before the accepted limits

**BLOCKED, not resolved.** DBOS OSS v1.10.0 returned passing results for five real-worker checks. Active restart, independent item failures, adding stages with patches, and paid-effect uncertainty have observed results. The provider-wait check does not prove a retained deadline: its event precedes the durable sleep, and its time bound also allows a reset timer. The repeatable command is `.scratch/catalog-workflow/eval/run.sh`; it exits `1` at the browser profile check.

The existing `NewBrowserSource` loads the recorded normal page and creates its profile database, but a second Chrome process using the same directory does not send the persistent cookie. Exact error: `second Chrome process must send the first process's persistent cookie`. Genuine-challenge runtime proof and actual image conversion remain unrun after that failure. Full evidence, source versions, checks, cleanup and limits (report removed).

No product code, product module, production configuration, paid call, scraping call or downstream ticket changed. Review also found that the initial runtime mount exposed checkout credential files; the corrected mount exposes only the evaluation directory. No live calls were observed. Next: approve a narrow browser close/profile investigation and a stronger saved-wait proof before rerunning this gate.

## Answer

**Resolved under accepted limits.** The user authorized continuation despite the two findings above. The fresh baseline reproduces the cookie failure (exit `1`), while the revised `.scratch/catalog-workflow/eval/run.sh` exits `0` with explicit accepted-limit notices. It runs the five unchanged DBOS process scenarios, the existing browser against normal/challenge fixtures, actual vips conversion matching `cmd/presize-images/vips.go`, and profile-volume storage across separate disposable containers. Cookies still do not persist in the observed check; the wait scenario still does not prove the saved deadline. Neither becomes a passed guarantee.

Current commands, results, deployment constraints, cleanup ownership and retained failure receipts (report removed). Only the approved evaluation/evidence files, this ticket and the map changed. No product module, code, live configuration, paid call, scraping or downstream implementation changed. The parent owns stack/worktree cleanup after inspection. Ticket 02 is ready.
