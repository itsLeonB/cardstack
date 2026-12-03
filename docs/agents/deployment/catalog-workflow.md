# Catalog worker

**State: implemented and verified locally, with review fixes accepted. No deployment is authorized.** The worker host is not chosen and must not be Railway. The API keeps its existing Railway configuration. [Approved scope](../../../.scratch/catalog-workflow/simplified-runner.md) replaces the old orchestration requirements. Old evidence reports were removed at the user's request.

## Start and Restart

1. Sign in to Admin with an allowlisted account and select **Start**. The authenticated API commits one small `catalog_runs` row, then sends one bounded authenticated request with the saved run ID to the worker. It retains that row and a safe error if delivery fails or times out.
2. Inspect the saved run's step, state and last safe error. The always-on worker accepts the request without waiting for the commands to finish. Closing Admin or cancelling the request must not cancel accepted work. One active execution must reject duplicate or concurrent triggers.
3. After failure, process death or a lost trigger, select **Restart** on that same row. Restart retries the failed/interrupted step and executes the remaining steps; it does not repeat earlier successful steps or create a Retry tree. An API timeout does not prove the worker stopped and must not let another execution take its work.
4. Keep known provider job IDs and collect those jobs without another paid create. Unknown Gemini acceptance produces a clear error, not an automatic paid retry. The user accepts a possible duplicate charge when manually restarting unknown acceptance; there is no separate uncertainty-review or duplicate-approval gate.

The worker runs the existing command operations in order with their live-row writes and skip/retry rules. It has no idle SQL polling, external queue, scheduler or guaranteed automatic continuation after a process restart. A host may restart the process; that does not restart an interrupted command. Source precedence, Admin ownership, partial results, image freshness and current-image scan-vector guards remain required. No per-item workflow-progress tables replace the small run row.

## Private settings and transport

| Process | Settings |
| --- | --- |
| API | Existing backend settings, server-only `CATALOG_WORKER_URL` and `CATALOG_WORKER_TOKEN` |
| Worker | Existing `APP_ENV`, `DB_*`, `R2_*`, `GEMINI_API_KEY`, `EMBEDDING_MODEL`, `IMAGE_BASE_URL`, shared server-only `CATALOG_WORKER_TOKEN` and existing port configuration |

The endpoint is `POST /internal/catalog-runs/{runID}/start` with bearer authentication and `Idempotency-Key: <dispatch_id UUID>`. The API saves this one-use ticket on the same run row. The worker accepts only its exact pending ticket and rotates it before effects, so replaying a consumed request cannot rerun a failed step. Ordinary Start does not dispatch the future ticket of an active run; explicit Restart must first acquire execution ownership. Treat the worker URL as trusted operator configuration, never request input. Use HTTPS across public networks; private HTTP is allowed for local compose/private-host traffic. Keep the token out of frontend variables, bundles and logs. Reject missing/wrong authentication, invalid run IDs and concurrent execution.

Keep application data in the existing `DB_HOST`, `DB_PORT`, `DB_USER`, `DB_PASSWORD` and `DB_NAME` settings. Use a direct/session connection where session locks are used, not transaction pooling. Preserve case-insensitive rejection of known `-pooler` hosts; the operator must verify other proxies. Use `PGSSLMODE=verify-full` with verified certificates for remote production access. Use ordinary application migrations and least-privilege runtime permissions. There is no separate history URL, connection-confirmation flag, engine schema/version/executor configuration or worker `-migrate` mode. The unpublished feature-migration chain is consolidated into `20261207000000_catalog_background.sql`, with only the small run row and used catalog/image/embedding fields. The user confirmed that experimental migration data is disposable. Use fresh test databases; do not apply this rewritten chain over a database that recorded the discarded versions. Pre-feature migrations remain unchanged.

The worker returns `202 Accepted` for accepted work, `409` when busy or the row cannot run, `401` for missing/wrong authentication and `400` for an invalid ID. `GET /health` returns `200` without SQL. Bind with `APP_PORT` (default `8080`). The API client has a five-second timeout, does not follow redirects, and accepts a bare configured HTTP(S) origin without credentials, query or fragment. Missing or invalid request tickets return `400`; consumed tickets return `409`. Configure HTTPS for public connections.

Admin keeps `POST /admin/catalog-runs`, `GET /admin/catalog-runs?run=<id>` and `POST /admin/catalog-runs/{id}/retry`; the last button says **Restart** and retains the same row ID. The run exposes `id`, `state`, `step`, `error`, `createdAt` and `updatedAt`. States are `pending`, `active`, `failed` and `success`. Steps are `ingest-asia`, `ingest-collector`, `host-images`, `host-assets`, `submit-embeddings` and `collect-embeddings`.

Restart at collection only rechecks known jobs; it never goes back to submission. Missing/failed provider results leave their items eligible for the next explicit Start, matching the separate manual submit/collect operations. Good partial vectors remain saved. A temporary read error retries the existing provider ID at the saved collection step.

## Images, browser and storage

The API and worker remain separate images/processes. Build from the repository root:

```sh
docker build -t cardstack-api:local backend
docker build -f backend/catalog-worker.Dockerfile -t cardstack-catalog-worker:local backend
```

The worker bundles the Go HTTP server/command logic, Chromium and its sandbox helper, Xvfb, tini, vips and required libraries. Keep one always-on worker without deployment overlap. While work holds the execution lock, a blocking PostgreSQL socket wait detects session loss and cancels the owned command context without SQL polling; it cannot retract a remote effect that already completed. Allow at least 30 seconds for container shutdown. The supervisor must signal Go first, retain Xvfb while Go closes Chrome and preserve the worker's exit status. The existing browser-start guard is 30 seconds and graceful Chrome close is bounded at five seconds; the real local image passed direct Go stop, normal container stop and changed-hostname profile recreation.

Mount private persistent storage at `/home/nonroot/.cache/cardstack`. The checked image runs UID `65532`, primary GID `1000`, with a mode-0700 cache directory owned by `65532:65532`; give UID 65532 write access on the mount and verify that contract on the chosen host. Retain `tcgcollector-chrome` and `tcgcollector-pages` across restarts. Do not export profiles, expose cache contents, remove locks or delete storage to force startup. Keep the real sandbox enabled and verify it on the chosen host. Supply only needed worker credentials; keep Clerk, Admin allowlist, scan-photo and edge secrets out of the worker. Preserve preview isolation.

## Dokploy Compose setup (not deployed)

Dokploy Application → Dockerfile uses Swarm and does not expose the needed seccomp setting in the checked UI. Use a **Docker Compose** service with the same repository and the root `catalog-worker.compose.yaml` file. Select Docker Compose, not Docker Stack. Keep the Dockerfile unchanged. The [profile notes](../../../backend/infra/catalog-worker/README.md) record its upstream source and namespace exception. This permits Chrome’s sandbox setup without privileged mode, `CAP_SYS_ADMIN` or `seccomp=unconfined`; it is not a host-wide policy change.

1. Keep the new service stopped while you configure it. Select the release branch/commit and set Compose Path to `catalog-worker.compose.yaml` at the repository root. Disable automatic deployment until the host checks pass. Dokploy must clone the repository; do not paste only the YAML, because the build context and seccomp file come from the repository.
2. Copy only the worker settings listed above into Dokploy’s Environment editor. Add `CATALOG_WORKER_CACHE_VOLUME` with the **exact existing Docker volume name**, obtained from the old worker’s mount details. The external volume declaration refuses to create a new empty volume by mistake. If the old service uses a bind mount, retain that exact host path by replacing this service’s cache mount with a bind mount instead; do not substitute a new volume. For a first install with no prior profile, create one private Docker volume explicitly before deployment. Verify UID 65532 can write and the cache directory remains mode 0700. Never delete a profile or its locks to repair startup.
3. Add an HTTPS domain for service `catalog-worker`, container port `8080`, through Dokploy. The Compose file joins the external `dokploy-network` and publishes no host port. Use a direct/session database endpoint. The template fixes `PGSSLMODE=verify-full`; do not weaken remote TLS. It passes only named worker settings, not every variable in Dokploy’s environment.
4. In an approved maintenance window, let active work finish, disable the old Application’s automatic deployment and stop it before starting Compose. Never run two workers against the same browser profile. Deploy one Compose worker, confirm `GET /health` returns 200 and a request without the bearer token returns 401, then set the API’s `CATALOG_WORKER_URL` to the new HTTPS origin. Do not press Start/Restart until live work has separate approval. Confirm graceful stop and retained-profile startup on this host. If namespace startup still fails, inspect host AppArmor/user-namespace restrictions rather than disabling Chrome’s sandbox.
5. For rollback, stop Compose before starting the old service with the same unchanged cache storage. Restore the prior API URL if you changed it. The old service still needs a host policy that permits sandboxed Chrome; reverting the service type alone does not fix the original failure. Do not remove the volume, run migrations or reset catalog data as part of this cutover.

## Required proof before a release

1. Confirm the final API/worker transport, authentication, duplicate rejection, saved error and same-row Restart contract with controlled services and real compose Postgres. Prove request cancellation leaves accepted work running and a later-step restart retains earlier live data and known job IDs.
2. Build both images and prove non-root ownership, writable retained storage, real vips conversion, sandboxed Chrome startup, graceful Go/container stop and retained-profile recreation. The local proof uses the checked-in worker seccomp profile with Chrome sandbox enabled; target-host security support still needs verification.
3. Observe an HTTP-ready idle worker for a bounded window with no periodic SQL, then trigger it. No local observation proves that Neon always sleeps under other API traffic or reduces its bill.
4. Choose and approve a host before provisioning anything. Verify host sandbox support, TLS, permissions, persistent-volume ownership and graceful shutdown there before separately approving any live catalog work.

The obsolete executable evaluation stack and its unused fixtures are removed. The local runtime script checks HTTP readiness/authentication, a calibrated 70-second fixture-role SQL-log observation, same-row collection with no provider jobs, and process restart without automatic command continuation. It also retains split-image, vips, sandbox, ownership, graceful-stop and new-hostname profile checks. Pass both images built from the same final source:

```sh
bash scripts/tests/catalog-runtime/run.sh cardstack-catalog-worker:local catalog09_http_runner cardstack-api:local
```

The Dokploy configuration passed YAML validation, Compose configuration checks and a Compose Chrome-start smoke check on local Docker Engine 29.10.0. Fresh worker/API images passed `bash scripts/tests/catalog-runtime/run.sh cardstack-catalog-worker:dokploy catalog09_dokploy_seccomp cardstack-api:dokploy` with the checked-in seccomp profile. The same worker image under Docker’s default policy reproduced the exact namespace error with exit 134. No target-host or live-provider check ran.

The final rebuilt images passed this script: authenticated one-use dispatch, 70 seconds of HTTP-ready idle with zero SQL statement entries, vips conversion, sandboxed Chrome, graceful stops, profile reuse under a new hostname and process restart without automatic command continuation. Idle observation uses calibrated fixture-role SQL logs, not aggregate transaction counts that can include maintenance. This proves the local container behavior, not Neon suspension or billing. Profile bytes do not prove cookie persistence. Production hosting, TLS, permissions, restart and Neon billing remain unproved; no live deployment, migration, scrape or paid call is authorized.
