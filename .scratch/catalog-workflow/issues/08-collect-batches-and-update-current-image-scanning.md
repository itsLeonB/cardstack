# 08: Collect batches automatically and update scanning

**What to build:** After submission, the workflow waits durably, polls provider jobs and collects vectors without another operator command. Good results become usable for scanning while individual failures stay visible and retryable; old image results cannot become current.

**Blocked by:** 07 — Submit embedding batches with uncertainty review.

**Status:** resolved

### Waiting and collection

- [x] Persist known provider waits and schedule later checks through the durable engine, not a browser session, a long database transaction, or an operator-run collect command. Worker restart during a wait resumes the known job without resubmitting it.
- [x] Preserve current provider state handling and vector/key validation where valid. Match results to the recorded Cards, image versions and model, not result position.
- [x] Store successful vectors from partial batches. Record failed or missing items durably and expose them for eligible failed-only retry, rather than losing good vectors or relying solely on logs.
- [x] Keep running jobs pending, handle terminal provider failures explicitly, and make unreadable-job recovery visible. Ordinary temporary failures obey the shared bounded retry policy; unresolved acceptance remains governed by ticket 07, not automatic resubmission.
- [x] Apply collection idempotently. A crash after vector writes but before marking a batch collected must not duplicate domain results or discard completed progress.

### Current-image safety and Admin outcomes

- [x] A late vector for an obsolete image must not mark the current image embedded or become the current scanning candidate. Preserve configured model/source matching and image-version eligibility through the database-backed matching path.
- [x] Recheck current image and Source state before applying delayed results or retrying failed items. An intervening Admin image edit must not be overwritten by completion of an earlier job.
- [x] Show provider waits, partial failures, collected work and finished-with-issues in the existing Admin view. Let unrelated Cards reach readiness without waiting for every batch or image to succeed.
- [x] Keep the existing collection entry point compatible with version-aware collection and shared safety rules. Do not change scanning accuracy thresholds, embedding models, or Published semantics.

### Verification

- [x] Extend the primary harness with durable wait/restart, known running and terminal states, partial/missing results, repeated collection, and a crash between vector persistence and completion recording.
- [x] Prove the scan-facing database query uses the applicable image version/model and retains unaffected candidates. Include a late result after image replacement and a successful Card beside a failed one.
- [x] Confirm failed-only retry does not resubmit successful current-image embeddings or bypass an uncertain-submission guard. No real Gemini call is needed.

## Answer

Implemented shared automatic collection on checked source `7c095d7718b53e760c86d712289a770a533743ad`, including integration `aa41b61b` and ticket 07 fix `c770a129`. The existing batch now saves provider waits, bounded read attempts, safe issues and per-image outcomes. DBOS schedules actual waits and resumes known jobs after worker death. Good partial vectors become scan-usable; failed/missing current items can retry without redoing successes or bypassing uncertainty. Old image/owner results cannot replace current vectors. Manual collect shares admission and outcomes. Confirming an original uncertain job admits one collection-only run and does not create another paid job.

Full backend and Admin gates, the affected user-app typecheck, normal generators, YAML and whitespace checks pass after the integration merge check. Real API/process/Postgres tests cover wait restart, partial/missing/foreign keys, terminal and unreadable states, GET/download quota pacing, crash after vector commit, failed-only retry and known-job confirmation after run completion. The actual Admin route adds only distinct wait/result/issue proof. Acceptance, exact commands, repaired failures, receipts and limits (report removed).

Cookie persistence and exact saved-wait deadline preservation remain the accepted unproved limits. No paid call, live scrape, deployment, push or PR occurred. Ticket 09 still owns full-flow/deployment preparation and branch review.

## Comments

Final review also found create-response Retry-After guidance was lost. Shared submission now saves a provider cooldown on the existing intent and paces other ready creates, manual entry and restarted workers even after the attempt budget stops. Controlled seconds/HTTP-date and actual fifth-attempt cases pass; ambiguity still cannot authorize another charge. Both review axes, repair response, commands and limits (report removed). Parent fresh recheck and cleanup remain pending; production approval remains absent.
