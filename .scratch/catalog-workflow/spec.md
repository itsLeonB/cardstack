# Recoverable catalog workflow

**Historical design.** [Approved small-runner scope](simplified-runner.md) supersedes this document's DBOS, per-item workflow progress, automatic recovery, durable waits and uncertainty-review requirements. Retain the domain requirements below, not the old orchestration. The [current runbook](../../docs/agents/deployment/catalog-workflow.md) describes the replacement and its verification state. Obsolete evaluation code and evidence reports were removed; old commands and results below are historical, not current proof.

Status: resolved (original design checkpoint; replacement pending)

Local implementation, all nine tickets, final Standards/Spec fixes and task cleanup are complete on `feat/catalog-workflow`. Delivery and verification (report removed). Production deployment is not authorized or proved; the accepted limits below remain.

The user confirmed the feature design and the DBOS Go OSS validation plan, then explicitly authorized implementation despite the two findings below. Browser cookie persistence and exact saved-wait deadline recovery remain recorded limits, not blockers to implementation. This approval does not waive durable workflow progress, paid-submission guards, other validation checks, or authorize live deployment, scraping, or paid calls.

## Accepted validation limits

- The isolated Chrome cookie test failed. This does not prove that required Collector state is lost and must not block product implementation. Keep the browser profile requirement, but do not claim cookie persistence has passed.
- The existing wait test proves recovery near a wait, not that restart preserves the original deadline. This test gap must not block product implementation; retain it as an explicit verification limit.
- These two accepted limits override the stop-before-adoption rule only for those findings. Continue the remaining local checks and the ticket graph. Source: the user instructed, “i dont think those 2 points should block implementation, continue”.

## Problem Statement

An operator must run several commands to ingest catalog content, host images, submit image-embedding batches, and collect the results before Cards can support scanning. The commands save some progress, but they do not expose one durable run with per-item outcomes and recovery controls in the Admin app. A partial failure can leave useful work complete while the operator must inspect logs and decide what to rerun.

The operator wants one whole-catalog action that survives a worker crash, skips work that remains current, and lets unrelated Cards continue after an item fails. The operator also wants Pokémon Asia to replace TCG Collector content when the official source becomes available, without losing Admin metadata, existing record identities, visibility settings, or useful logos.

Image presence is not image freshness. A changed upstream image must refresh its hosted image and Card Embedding, while an unchanged upstream image must not replace an Admin-uploaded photo merely because the two differ. An uncertain paid batch submission must not cause an automatic duplicate charge.

## Solution

Add a catalog workflow screen to the Admin app with Start, progress and errors, and Retry failed. A manually started run covers the whole catalog. Only one workflow can be active; while it is active, disable creation and show a link to that workflow. Closing the Admin app does not stop the work.

A hosted Go worker uses durable progress in Postgres to ingest sources, host missing or changed assets, submit embedding batches, wait for them, and collect results. It calls existing Go services rather than interpreting command exit codes. Successful items continue independently, and a restarted worker resumes saved work rather than starting the entire run again.

Apply the agreed Source rules in the data-writing services. Preserve Admin metadata, replace Collector content with matching Asia content, and rebuild embeddings only for the applicable image version and model. Show blocked sources, failed items, warnings, and uncertain submissions in Admin. Retry ordinary temporary failures up to five total attempts with backoff; after that, leave a visible issue for manual retry. Uncertain Gemini submissions require separate Admin review before another paid submission.

Validate DBOS Go OSS first because one automatically restarted worker is enough and the operator prefers Postgres without a workflow-library subscription. Do not adopt it until restart, upgrade, deployment, and partial-failure tests pass. A failed validation is a concrete blocker, not permission to silently choose a paid product or build a custom workflow engine.

## User Stories

### Starting and viewing runs

1. As an Admin, I want to start a whole-catalog workflow from the Admin app, so that I do not need to run a sequence of terminal commands.
2. As an Admin, I want a stable workflow link after starting, so that I can return to the same run later.
3. As an Admin, I want Start disabled while a workflow is active, so that I do not create duplicate work.
4. As an Admin, I want a link to the active workflow instead of another Start action, so that I can inspect the work already running.
5. As an Admin, I want closing or reloading the Admin app to leave the worker running, so that the browser is not responsible for execution.

### Progress and recovery

6. As an Admin, I want stage and item counts, so that I can distinguish completed work from work still pending.
7. As an Admin, I want visible errors, warnings, attempt counts, and retry state, so that I can understand what needs attention.
8. As an operator, I want a worker to recover saved progress after the host restarts it, so that a crash does not require rerunning commands.
9. As an Admin, I want successful Cards to proceed when another Card fails, so that one bad image does not delay the whole catalog.
10. As an Admin, I want the run to finish with visible issues when no more work can proceed, so that it does not appear to run forever.

### Source preference and identity

11. As an Admin, I want Pokémon Asia checked before applying TCG Collector fallback content, so that the preferred source supplies available content.
12. As an Admin, I want existing Pokémon Asia metadata skipped, so that a run does not rewrite data that the policy says to keep.
13. As an Admin, I want matching Collector content replaced when Asia now supplies it, so that fallback content can move to the preferred source.
14. As an Admin, I want source takeover to preserve Card and Expansion Set IDs, so that Inventory Entries and other references remain valid.
15. As an Admin, I want source matching to use established identities rather than translated names, so that takeover does not merge unrelated Cards.

### Protected content and visibility

16. As an Admin, I want my metadata edits protected from ingestion, so that a source refresh does not erase deliberate corrections.
17. As an Admin, I want an Expansion Set's Published setting preserved during takeover, so that ingestion does not expose content I have not published.
18. As an Admin, I want useful Collector-only logos retained, so that adopting Asia content does not remove assets Asia lacks.
19. As an Admin, I want image replacement to leave metadata ownership unchanged, so that an image update does not hand my metadata back to an ingester.
20. As an Admin, I want ambiguous source identities reported without destructive guessing, so that unrelated records remain separate.

### Image freshness

21. As an Admin, I want missing hosted images filled, so that newly ingested Cards can be displayed and embedded.
22. As an Admin, I want source-image changes checked even when Asia metadata is skipped, so that existing Cards can receive updated images.
23. As an Admin, I want an unchanged upstream image to leave my different uploaded photo alone, so that difference alone does not count as a source update.
24. As an Admin, I want the first upstream check of my edited Card to save a baseline and warn without replacing my photo, so that a first observation is not mistaken for a change.
25. As an Admin, I want a later upstream-image change to replace the hosted image and regenerate its Card Embedding, so that scanning uses the applicable image.

### Derived assets and batch work

26. As an Admin, I want unchanged completed image and embedding work skipped, so that another run does not repeat work without a reason.
27. As an Admin, I want series logos and Expansion Set covers processed without blocking ready Cards, so that unrelated asset work does not delay scanning.
28. As an Admin, I want submitted embedding batches polled and collected automatically, so that I do not have to run a separate collect command later.
29. As an Admin, I want good vectors from a partly failed batch retained, so that failed Cards do not cause successful Cards to be embedded again.
30. As an Admin, I want late results for an old image version prevented from marking a new image complete, so that scanning does not use stale completion state.

### Failures and retries

31. As an Admin, I want ordinary temporary failures retried with backoff for up to five total attempts, so that brief outages do not always require manual work.
32. As an Admin, I want exhausted or permanent failures shown with their affected items, so that I can address them without reading worker logs.
33. As an Admin, I want Retry failed to target failed or blocked work only, so that completed work stays complete.
34. As an Admin, I want a genuine Collector challenge recorded as a blocked source while independent work continues, so that normal execution does not wait for a person.
35. As an Admin, I want retries to recheck current Source ownership and image versions, so that an old run does not overwrite a later correction.

### Uncertain paid submissions

36. As an Admin, I want a possibly accepted Gemini submission shown as uncertain, so that a lost response is not reported as a definite rejection.
37. As an Admin, I want the system to try to identify the original provider job, so that recoverable paid work is not discarded.
38. As an Admin, I want explicit review before resubmitting uncertain work, so that another charge needs my approval.
39. As an Admin, I want a later run or ordinary Retry failed action unable to bypass that review, so that the same uncertainty does not create duplicate work through a different entry point.
40. As an Admin, I want unrelated Cards to continue while a submission needs review, so that one uncertain batch does not stop all progress.

### Access and operations

41. As an operator, I want workflow controls restricted to the existing Admin access rules, so that users and guests cannot start paid maintenance work.
42. As an operator, I want status and errors to omit credentials and private payloads, so that progress inspection does not expose secrets.
43. As an operator, I want a Postgres-backed Go solution without a required subscription, so that the workflow fits the accepted operating cost.
44. As an operator, I want a tested recovery and code-upgrade plan for one hosted worker, so that open workflows survive supported restarts and deployments.
45. As an operator, I want the browser profile and image tools proven in the worker environment, so that a design that works locally does not fail only after deployment.

## Implementation Decisions

### Validation gate and architecture

- DBOS Go OSS is the first validation candidate, not an adopted dependency. Validate the selected release against the current Go version, Postgres access and connection mode, schema permissions, worker lifecycle, and code-upgrade method without requiring commercial recovery features.
- The initial operating model is one hosted worker that its host restarts after a crash. Cross-machine failover is not required. Recovery must cover durable waits for provider batches as well as active item work.
- Call existing ingestion, hosting, and embedding services from durable work units. Do not make the workflow a shell wrapper around command exit codes, which cannot represent partial successes or individual failures reliably.
- Keep the business rules in the existing domain services and repositories. Durable orchestration coordinates them; it must not become a second implementation of Source ownership, source identity, image validation, or vector validation.
- Make work small enough to persist independent outcomes. Use Card or bounded-batch dependencies for card image and embedding work rather than a global dependency that requires every image to succeed. Do not build a general-purpose workflow engine inside the application.
- If validation fails, record the failed operation and unmet requirement and stop before adoption. Reconsider the recorded alternatives explicitly; do not silently add a subscription, a workflow server, or different recovery guarantees.

### Dependencies and work selection

- Run Asia discovery and ingestion before applying Collector fallback content. Collector depends on the existing Game and established source identity rules. A failed or blocked source must not prevent work on already available catalog data that satisfies its prerequisites.
- A Card needs a valid hosted image before its image embedding can be submitted. Batch submission and later result collection are separate durable steps, joined by the recorded provider job and item mapping.
- Series logos and Expansion Set covers have independent outcomes. Their failure does not block image embedding or scanning for otherwise ready Cards.
- A whole-catalog run fills missing work and checks the agreed image freshness rules. It does not blindly recreate every asset or embedding. Preserve source pacing and provider quotas when adding worker concurrency.
- Keep the existing configured model, dimensions, normalization and result validation. Model changes continue to make Cards eligible for the configured model; image version must also participate in derived-work freshness.

### Source policy and retained data

- Existing Asia-owned metadata remains unchanged. Matching Collector-owned Card and Expansion Set content may move to Asia when Asia supplies it. Retain original creator provenance, and record Asia as the last metadata updater when takeover succeeds.
- Preserve record IDs, identity fields, relationships, Published settings, and useful Collector-only logos. Do not implement source takeover by deleting and recreating records. Source absence is not permission to delete catalog content.
- Keep Admin-edited metadata protected. A qualifying upstream-image change may replace the image and rebuild its embeddings, but does not change who owns the metadata. If no qualifying change occurs, warn without changing the protected row.
- Reuse established Expansion Set code aliases and Card-number matching. Do not match translated names or invent a destructive match for known identity exceptions. Surface a conflict when a safe identity cannot be established.
- Preserve the existing missing-logo exception and display fallback. Published remains Expansion Set visibility, not a synonym for image or embedding readiness.

### Image versions and concurrent changes

- Persist the last observed upstream-image version separately from the currently hosted image, which may be an Admin photo. Use a reliable source revision or content fingerprint; a different URL alone must not be treated as proof of changed image content, and an unchanged URL must not conceal changed bytes.
- On the first upstream observation for an Admin-edited Card without a baseline, record that baseline and warn without replacing the photo. Later upstream changes may qualify for replacement. Collector-to-Asia takeover is a deliberate source change, not permission to overwrite protected Admin metadata.
- Associate hosted-image work, submission manifests and collected vectors with the applicable Card image version and embedding model. A result for an obsolete image must not become the current image's completed embedding.
- Recheck Source ownership and image version before applying delayed results or retries. Preserve later Admin changes rather than replaying an earlier mutation decision without validation.
- Keep existing valid catalog content available while work proceeds. Invalidate stale derived-image readiness explicitly; do not claim a current Card image has a matching embedding merely because an older vector exists. Do not add a whole-catalog atomic publication boundary.

### Durable records and recovery

- Persist run identity, engine identity/version, lifecycle state, per-stage and per-item outcomes, attempt counts, retry state, warnings, safe errors, and external job references. Reuse current batch and vector persistence where possible rather than creating competing records of the same fact.
- Persist upstream-image baselines, the image version used by derived work, batch submission intent and item manifests, and unresolved submission uncertainty. These records must survive process restart and remain authoritative across later runs.
- Enforce one active workflow with an atomic backend admission rule. A worker crash or browser reload must not release admission merely because the process or page disappeared; recovery must continue the recorded workflow.
- An ordinary Start cannot create another active workflow. Concurrent requests must produce at most one new run, and the rejected request must receive the active workflow reference. The Admin app disables creation and shows the link; the backend enforces the rule even when callers bypass the UI.
- Distinguish active work, provider waits, retry waits, successful completion, and finished-with-issues. Item outcomes must distinguish ordinary failure, a blocked source, and an uncertain submission. A run can finish with issues when no runnable or scheduled work remains; unresolved paid-submission guards continue to apply after that run ends.
- Recovery after a crash keeps completed durable work. An interrupted step may execute again before its completion was recorded, so database writes and external effects must retain their own idempotency or uncertainty handling.

### Failure policy and paid effects

- Ordinary temporary failures get at most five total attempts with backoff, respecting applicable provider retry guidance. Permanent failures and genuine source challenges must not consume endless automatic retries. A later explicit Retry failed action can start another bounded attempt cycle for eligible failed work.
- Retry failed revalidates current eligibility and targets only failed or blocked work. It does not redo completed work or grant approval for an uncertain paid submission.
- A genuine Collector interstitial produces a durable blocked-source outcome rather than waiting inside the normal workflow for a person. Independent work on available data continues, and Admin can request a later retry. Do not evade the site's challenge.
- Save submission intent and its stable correlation name before the provider call. Save the returned job ID and item mapping as soon as possible. Retain input material while provider acceptance is uncertain; do not delete it merely because a create response failed.
- Treat a lost response or crash after possible acceptance as uncertain, not definitely rejected. A display name is a correlation aid, not a documented idempotency guarantee. Finding no matching job through a best-effort list call does not prove that resubmission is safe.
- Try best-effort reconciliation, but require deliberate Admin resolution before another paid submission: confirm the original job or explicitly approve a possible duplicate charge. Preserve this guard across new runs and normal retries, including after a run finishes with issues. Unrelated work continues.
- Collect batches with idempotent writes keyed to the recorded items and applicable image version/model. Keep successful vectors from partial results, and retain failed or missing items as eligible failures rather than discarding the entire batch.

### Admin API and screen

- Use the existing Admin authentication, authorization, origin restrictions, error handling and generated API client conventions. Do not expose maintenance operations through ordinary user-facing catalog routes.
- Provide operations to start a whole-catalog run, inspect the active or selected run, inspect its item issues, retry eligible failed work, and explicitly resolve uncertain submissions. Starting work returns a durable run reference; inspecting it must not depend on the original browser session.
- The screen needs Start, progress and errors, and Retry failed. When work is active, disable creation and show the active-workflow link. Display source blocks and uncertain submissions distinctly from retryable item errors.
- Expose enough safe detail to explain progress: stage and item counts, affected content, attempts, last error or warning, retry state, and provider job references where useful. Do not return secrets, browser profile contents, raw source pages, or embedding input payloads as status data.
- Keep the uncertain-submission approval distinct from an ordinary failed-work retry. Explain the possible duplicate charge before the Admin approves it. Pause, resume and cancel controls are not part of this first screen.

### Deployment and compatibility

- Prove that the worker environment can run the existing browser with its persistent profile and the required image tooling. The false Cloudflare-detection fix does not establish a guarantee that genuine challenges never occur or that the browser runs in the current production image.
- Preserve saved work across host-driven process restart. Validate workflow-code version matching and a safe upgrade path; do not assume a new worker can replay any old history safely.
- Reuse existing Go entry points and services as appropriate. Avoid breaking existing manual commands, but do not allow a legacy command to bypass new admission or paid-submission safety rules while operating on the same protected work.
- Keep test and verification work in the shared compose environment. Do not call real scraping sites, R2 or paid Gemini APIs from routine automated tests.

## Testing Decisions

### Primary feature boundary

- Proposed primary seam for the user's check: the Admin HTTP API through the real catalog workflow coordinator and worker to real Postgres. Use controlled source input and existing external adapter interfaces for image fetching, object storage and batch embedding. Do not mock the workflow engine, database, or the saved state whose recovery the test claims to prove.
- Prefer one feature harness at that boundary. Reuse the existing real-Postgres Admin route fixture and existing generated external-dependency mocks. Add only worker-process lifecycle control needed to exercise real restart behavior; do not add production flags, wrappers or exports solely to make tests inspect internal state.
- A good test asserts observable progress, returned errors, stored domain outcomes, externally visible effects, or recovery after process death. It must fail for a credible regression and must not depend on private helper names, exact step ordering without a business reason, or a copied workflow definition.
- Give each behavior one primary proof owner. Extend existing fixtures and tables. Add a lower-level test only for a distinct contract, such as a new SQL statement, provider wire format or parser boundary, rather than repeating the same feature scenario at every layer.

### Required feature proofs

- Race two start requests and prove one active workflow, one set of external work, and an active-run reference for the other caller. Prove the same admission after worker restart and while waiting for a batch.
- Exercise the Source policy as a table: missing content, existing Asia metadata, Collector-to-Asia takeover, Admin metadata protection, unchanged upstream image, first protected-image baseline, later image change, preserved IDs/Published/logo, and ambiguous identity without a destructive merge.
- Combine a failed image or source with successful Cards and prove that independent work proceeds. Prove five total attempts for an ordinary temporary failure, terminal issue visibility, and failed-only retry without repeating completed work.
- Exercise changed-image work and delayed batch results. Prove that an old image result cannot mark a newer image complete, that later Admin edits survive retry, and that partial batches retain their successful vectors while failed or missing items remain visible.
- Control provider responses around submission acceptance, then stop and restart a real worker. Prove that uncertainty persists, inputs remain available, unrelated work proceeds, and new runs or ordinary retries cannot resubmit without explicit Admin approval. Also cover recoverable known-job collection and idempotent repeated collection.
- Exercise genuine challenge input as a blocked Collector source, not a human wait or challenge bypass. Verify existing non-challenge pages still reach parsing; reuse the existing challenge-detection fixtures instead of making a second source of parser truth.
- Prove Admin-only access, existing origin restrictions, and safe status/error responses. Assert that secrets and raw inputs do not appear in workflow responses.

### Runtime validation and prior art

- Before engine adoption, run a small DBOS OSS experiment using real Postgres and a real worker process. Stop it before and after external response boundaries, during collection and during a durable wait; restart it and inspect the public outcomes. Test the chosen upgrade approach against an open workflow, not only a clean startup.
- Process-restart tests need committed, isolated fixtures visible to the worker's own connections. Do not claim cross-process durability from a test that encloses all state in a transaction the worker cannot observe.
- Prior art includes the Admin Card route tests for real-Postgres feature proofs and protected-record behavior, the embedding service tests for generated BatchEmbedder and ImageFetcher mocks and partial results, the embedding repository tests for database eligibility and upserts, and the Collector challenge-detection tests for real versus false interstitial markers.
- For the Admin screen, follow the existing Card-screen tests that render the actual route with its router and query client and controlled API responses. Own only distinct UI behavior here: disabled creation plus the active link, progress/errors, failed-only retry, and explicit uncertainty approval. Do not repeat backend Source and durability tests in browser tests.
- Run affected tests and fast checks through the shared verification scripts; run full required component checks before merge. No live paid calls are required to establish the feature contract. Browser/runtime hosting and any live provider smoke test require separate, bounded validation and an explicit report of what ran.

## Out of Scope

- Scheduled catalog refreshes, recurring ingestion, automatic workflow triggers from Admin edits, and user-started maintenance workflows.
- Per-Expansion Set or arbitrary stage-selection controls, multiple concurrent whole-catalog runs, and automatic cross-machine failover.
- Pause, resume and cancel controls; a new general workflow dashboard; and whole-catalog atomic publishing or source takeover that changes Published automatically.
- Unapproved paid workflow subscriptions, an extra workflow service without a demonstrated need, a custom durable-execution engine, challenge evasion, or a guarantee of permanently challenge-free scraping.
- Automatic deletion of missing upstream content, translated-name identity guesses, changes to Card matching accuracy or embedding models, and a promise of exactly-once remote jobs or charges.

## Further Notes

- The [research note](research/go-durable-execution.md) compares Temporal Go, River core and Pro, DBOS Go, Restate Go, and a simple command baseline against primary sources. The user's single-worker and no-subscription preferences make DBOS OSS the first candidate to validate, not a final selection.
- [GLOSSARY.md](../../GLOSSARY.md) records the agreed Source meaning. [ADR-0021](../../docs/adr/0021-catalog-rows-record-who-created-and-last-updated-them.md) retains the original no-cross-source-overwrite decision and links to this changed design. Current code still follows that older ownership rule; implementation must change the shared write paths, not only workflow order.
- The existing image-hosting, pre-sized-asset and Gemini/pgvector decisions remain in force. [ADR-0018](../../docs/adr/0018-card-image-embeddings-come-from-gemini-and-live-in-pgvector.md) already describes asynchronous batch persistence and the known concurrent-submit limit. Reuse valid existing behavior instead of replacing it solely to adopt a framework.
- The [recorded browser fix](../tcgcollector-ingestion/issues/09-challenge-detection-matches-interstitial.md) removed false challenge pauses. A partial live refresh needed no clearance; it was not a complete unattended-hosting test. The requested blocked-source behavior is a change to the current genuine-challenge wait path.
- The [Gemini idempotency follow-up](research/go-durable-execution.md#gemini-submission-idempotency-follow-up) found no documented unique-name, caller-request-key or complete lookup guarantee for this embedding API. Preserve the agreed Admin-review policy instead of presenting best-effort lookup as safe deduplication.
- This document replaces the interview draft with the implementation-facing spec. The feature requirements and validation plan are confirmed. The primary test boundary above is presented for the user's seam check; no new interview is required to read or use the spec. Marking it ready-for-agent does not bypass the engine validation gate or grant product execution approval.
