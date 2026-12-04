# 09: Finish good work despite failures

**What to build:** A run keeps useful progress and finishes independent work when one source or image operation fails. Admin sees the true outcome, and Restart reselects saved unfinished state on the same run.

**Blocked by:** 08: Share discovery and repair first.

**Status:** ready-for-agent

**Spec coverage:** User stories 26, 43, 44, 45, 46, 47, 48, 49, 50, 51, 52 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Change the existing runner integration and result reporting, not the architecture decision against a separate restart-progress module or failed-only item ledger.

- [ ] Genuinely missing images leave work non-Final and finish with warnings. Real network or storage errors remain retryable and produce a partial-failure report after safe independent ingestion and eligible later work finishes.
- [ ] A failed fetch means unknown availability, not source absence. Preserve known source records, usable images and completed writes; do not clear state or fabricate successful checks.
- [ ] Expose completed, missing-image, hosting-only, pending-review and real-error outcomes in the Admin app without leaking raw provider details, tokens or private data.
- [ ] Restart reuses the existing run, respects admission/dispatch ownership and never interrupts a live worker. The repair pass selects current eligible source/image state, including unlinked retries.
- [ ] Keep existing saved source-step restart cases usable when integration changes source-wide execution into the shared flow. Do not strand an already-failed run merely because a step name or execution arrangement changed.
- [ ] Permit a successful non-Final availability check to repeat. Preserve meaningful outer checkpoints and embedding state, but add no per-run Card success ledger or new generic workflow engine.
- [ ] Preserve known embedding jobs and unknown-acceptance/duplicate-charge warnings even when another step also fails. Do not turn partial-error handling into an automatic retry of an uncertain paid submission.
- [ ] Treat admission, configuration or persistence failures that make further safe work impossible as hard errors, not missing-image warnings.
- [ ] Prove a mid-run source/storage failure, independent downstream progress, retained writes, hosting-only recovery, a later Admin edit and same-run Restart through the real workflow/worker/Postgres seam. Retain independent worker protocol tests.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
