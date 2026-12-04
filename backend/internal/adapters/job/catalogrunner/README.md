# Catalog worker

The worker accepts authenticated HTTP triggers and executes the existing catalog command operations in the background. The [approved scope](../../../../../.scratch/catalog-workflow/simplified-runner.md) replaces the old engine and per-item workflow progress. The [worker runbook](../../../../../docs/agents/deployment/catalog-workflow.md) owns private settings, image/browser requirements, operator steps and release limits. Core implementation, review repairs, full component checks and local final-image verification are complete. No deployment is authorized.

## Run contract

The authenticated Admin API saves one small `catalog_runs` row and sends its ID to an always-on HTTP worker. Accepted work continues after request cancellation or browser closure. Enforce one active execution, including duplicate delivery and concurrent Start/Restart. Keep the saved row and safe delivery error after an HTTP timeout; a timeout must not let another request take work from a running worker.

Run the existing command operations in order. Save the current step, state and last safe error on that same row. Manual **Restart** retries the failed/interrupted step, then executes remaining steps without repeating earlier successful steps. There is no idle SQL polling, automatic boot resume, per-item workflow progress, Retry tree, durable timer, queue or scheduler.

The implementation contract uses `POST /internal/catalog-runs/{runID}/start` with a server-only bearer token and `Idempotency-Key` containing the saved `dispatch_id` UUID. Acceptance rotates that ticket before effects; replay cannot authorize another attempt. Explicit Restart obtains execution ownership and uses the next ticket on the same row. A blocking protocol wait cancels owned work after lock-session failure, with no SQL poller. Successful admission returns `202 Accepted`; `GET /health` performs no SQL. The worker uses `APP_PORT` (default `8080`); API transport uses `CATALOG_WORKER_URL` and both processes use `CATALOG_WORKER_TOKEN`. The saved steps are `ingest-asia`, `host-images`, `host-assets`, `submit-embeddings` and `collect-embeddings`. The combined `ingest-asia` step shares both sources’ discovery, repairs existing Cards and their images, then creates new Cards. Restart accepts an old `ingest-collector` checkpoint at that combined step. States are `pending`, `active`, `failed` and `success`. The public Admin retry route stays compatible; its button says **Restart** and reuses the row ID. Run the verification commands in the runbook against the final source and both rebuilt images.

## Data that must remain correct

Preserve live catalog/source/image/embedding rows, source priority, Admin edits, Published, record identity, useful Collector logos and partial-result writes. Reuse existing command skip/retry behavior and protected shared writes. See [Source ownership](../../../../../docs/adr/0021-catalog-rows-record-who-created-and-last-updated-them.md).

Source-image observations remain separate from hosted image versions. Routine ingestion skips confirmed Asia records with validated, hosted Asia images; hosting retries do not repeat source details. Unfinished records remain eligible without a Card, while review-only records wait. Non-Final availability checks can repeat. Preserve independent Admin image maintenance, immutable hosted keys, pending Admin-upload protection and locked ownership/version checks. Collection and scanning must use the current hosted image/model; late results must not replace a current vector. Keep real vips transforms and existing manual entrypoints.

Known provider job IDs and the manifests needed to collect them remain business data. Reuse known jobs rather than paying for another create. Make one paid create attempt per explicit submission; unknown acceptance returns a clear error and never automatically replays a paid create. The user accepts a possible duplicate charge on manual Restart after unknown acceptance. The old uncertainty-review/approval controls are not part of this contract.

## Browser and historical proof

Keep Chrome sandboxing, the private persistent profile/page-cache volume, non-root ownership and graceful supervisor shutdown. Signal Go before Chrome/Xvfb; let Go close Chrome before Xvfb exits. A process restart does not guarantee command continuation. Cookie persistence, host security and production operations need their own proof; retained profile bytes are not cookie proof.

Old evidence reports and obsolete executable experiments are removed. The user approved replacement of the unpublished feature-migration chain after confirming that its test data is disposable. The clean migration creates no per-item or engine-history tables. Pre-feature migrations and production databases remain untouched.
