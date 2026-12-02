# 02: Run missing-card-image hosting from Admin

**What to build:** The first useful whole-catalog workflow: an Admin starts a run that hosts missing Card images, follows its progress, and retries failed work without a terminal. The run survives browser closure and worker restart. This slice reports its supported image-hosting work honestly; later tickets add ingestion and embeddings, not a stage-selection menu.

**Blocked by:** 01 — Validate DBOS OSS recovery and worker hosting.

**Status:** resolved

### Admin behavior

- [x] Provide Admin-only Start, a durable workflow link, stage and item progress, safe warnings and errors, attempt/retry information, and Retry failed. Apply the existing Admin authorization and origin restrictions.
- [x] Disable creation while a workflow is active and display its link. Enforce admission atomically in the backend: racing requests create at most one workflow, and the losing caller receives the active reference.
- [x] Closing or reloading the Admin app does not stop execution. Recovering a worker continues the same workflow rather than releasing admission and starting another.
- [x] Process existing catalog Cards with missing hosted images through the current hosting services. Preserve current image validation and skip already hosted images; do not alter Source metadata or existing images in this slice.
- [x] Show successful completion or finished-with-issues once no runnable or scheduled work remains. A failed image does not prevent unrelated Cards from completing.

### Retry and shared-service safety

- [x] Retry ordinary temporary failures with backoff for at most five total attempts. Permanent errors stop automatically. Retry failed opens a new bounded attempt cycle for eligible failures only and cannot run alongside another active workflow.
- [x] Persist the run and item outcomes needed for independent recovery. An interrupted unit may repeat before its result was recorded, but committed outcomes must not be lost or presented as pending again.
- [x] Reuse current hosting and object-store behavior rather than shelling out to commands. Any needed extraction stays within this production use; do not create a general workflow abstraction or test-only production interface.
- [x] Keep the existing manual hosting entry point usable, but prevent it from competing with protected work during an active workflow. Put shared admission and mutation safety in production code, not only the Admin UI.

### Verification

- [x] Prove the behavior through the Admin API, real worker and real Postgres with controlled external image/object-store behavior. Cover concurrent starts, partial failure, five attempts, failed-only retry, and restart with completed work preserved.
- [x] Add only distinct UI proof for Start, the disabled creation state and active link, progress/errors, and retry. Check that workflow responses omit credentials, raw inputs, and browser-profile data.
- [x] Use the shared compose and verification scripts. Retain the validated workflow-version upgrade strategy when this slice introduces production workflow history.

## Answer

Resolved on `t3/catalog-missing-image-hosting`, based on integration `a8d63f79`. The Admin route starts and inspects one durable missing-Card-image run, shows safe item issues and retry waits, and retries only still-eligible failures. A real DBOS OSS `v1.10.0` worker resumes the same run after process death. Shared admission protects manual hosting; source Card objects use a separate key from outstanding Admin uploads. Source metadata and existing hosted images stay intact.

Full backend verification (including race tests), full Admin verification (112 tests), generated contracts, the user-app image consumer/typecheck and static worker build pass. Acceptance, exact commands, repaired failures, retained limits and receipts (report removed). The [worker notes](../../../backend/internal/adapters/job/catalogworkflow/README.md) retain the validated stable-version/executor and patch upgrade method. Cookie persistence and exact saved-wait deadline recovery remain accepted, unproved limits; neither was investigated here.

This slice does not implement ingestion, logos/covers in the durable worker, image freshness or embeddings. No live calls, paid calls or deployment ran. The actual Admin route passes router/query tests in JSDOM; visual browser verification and production host checks remain not run. Parent owns integration and stack/worktree cleanup.
