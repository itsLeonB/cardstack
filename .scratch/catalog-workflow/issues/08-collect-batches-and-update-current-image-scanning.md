# 08: Collect batches automatically and update scanning

**What to build:** After submission, the workflow waits durably, polls provider jobs and collects vectors without another operator command. Good results become usable for scanning while individual failures stay visible and retryable; old image results cannot become current.

**Blocked by:** 07 — Submit embedding batches with uncertainty review.

**Status:** ready-for-agent

### Waiting and collection

- [ ] Persist known provider waits and schedule later checks through the durable engine, not a browser session, a long database transaction, or an operator-run collect command. Worker restart during a wait resumes the known job without resubmitting it.
- [ ] Preserve current provider state handling and vector/key validation where valid. Match results to the recorded Cards, image versions and model, not result position.
- [ ] Store successful vectors from partial batches. Record failed or missing items durably and expose them for eligible failed-only retry, rather than losing good vectors or relying solely on logs.
- [ ] Keep running jobs pending, handle terminal provider failures explicitly, and make unreadable-job recovery visible. Ordinary temporary failures obey the shared bounded retry policy; unresolved acceptance remains governed by ticket 07, not automatic resubmission.
- [ ] Apply collection idempotently. A crash after vector writes but before marking a batch collected must not duplicate domain results or discard completed progress.

### Current-image safety and Admin outcomes

- [ ] A late vector for an obsolete image must not mark the current image embedded or become the current scanning candidate. Preserve configured model/source matching and image-version eligibility through the database-backed matching path.
- [ ] Recheck current image and Source state before applying delayed results or retrying failed items. An intervening Admin image edit must not be overwritten by completion of an earlier job.
- [ ] Show provider waits, partial failures, collected work and finished-with-issues in the existing Admin view. Let unrelated Cards reach readiness without waiting for every batch or image to succeed.
- [ ] Keep the existing collection entry point compatible with version-aware collection and shared safety rules. Do not change scanning accuracy thresholds, embedding models, or Published semantics.

### Verification

- [ ] Extend the primary harness with durable wait/restart, known running and terminal states, partial/missing results, repeated collection, and a crash between vector persistence and completion recording.
- [ ] Prove the scan-facing database query uses the applicable image version/model and retains unaffected candidates. Include a late result after image replacement and a successful Card beside a failed one.
- [ ] Confirm failed-only retry does not resubmit successful current-image embeddings or bypass an uncertain-submission guard. No real Gemini call is needed.
