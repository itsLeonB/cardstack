# Test environment: the compose stack

One compose stack (`compose.yaml` at the repository root) gives agents and CI the same database, API, apps and tooling. A host toolchain (`go`, `gofmt`, `bun`) is fine for quick checks. Never install a toolchain or provision a database of your own: for verification gates and anything needing Postgres, use the stack (`docker compose exec`, or the script that brings up what the step needs). Test-writing conventions live in `docs/agents/conventions/backend.md`, under "Testing".

## The stack

| Service | What it is |
| --- | --- |
| `db` | `pgvector/pgvector:pg18`, throwaway data (`down` removes it). The tests require pgvector (ADR-0005, ADR-0018). |
| `migrate`, `api` | The unchanged production backend image (`backend/Dockerfile`): its migrate binary once, then the API. The API restarts itself after a crash (`restart: on-failure:5`); after five failed restarts `api-ready` goes unhealthy and `docker compose up --wait` fails loudly (`docker compose ps` shows the exited container). |
| `api-ready` | A sidecar whose health check asks the API from outside, because the API image has no shell. `up --wait` returns once the database is ready, the migration finished and the API answers. |
| `web`, `admin` | The user app and the Admin app from production-style images (`frontend/app.Dockerfile`, `admin/app.Dockerfile`), each served by `tools/serve.ts`, which reads that app's own `vercel.json`. |
| `backend-tools`, `frontend-tools` | Long-lived tooling containers with the repository bind-mounted at `/workspace`, running as your user. `backend-tools` has Go, a C compiler (the race detector needs cgo) and the pinned lint tool. `frontend-tools` is the official Playwright image at the version `frontend/package.json` pins, plus bun, and serves both frontend packages. |
| `seed` | Profile `seed`: loads the end-to-end fixture, `backend/internal/adapters/db/postgres/testdata/e2e_seed.sql`. |

Each worktree gets its own stack (the built images carry fixed tags such as `cardstack-web:local`, shared by every worktree: each script run rebuilds its own, so a bare `docker compose up` without `--build` may pick up another worktree's image): the project name is the directory's name, and no host port is published, so containers reach each other by service name (`db`, `api:8080`, `web:3000`, `admin:3001`) and two worktrees can run at once. `docker compose down` leaves nothing behind but the named package caches (`cardstack-go-cache`, `cardstack-bun-cache`, shared by every worktree).

## Checkpoint commits and completion

The pre-commit hook and `docs/git.md` define the fast commit checks. Run affected tests and report failures. A checkpoint commit or push records work; it does not mean the work is complete. Never bypass the pre-commit hook.

Finish focused regressions and any independent review required for the task before the final full verification run. Fix review findings and rerun affected tests first, then run the full gates on the unchanged final source.

Before declaring code or configuration work complete or ready to merge, run the full verification script for each affected component on the final source, including required authenticated end-to-end tests. Fast checks or a focused package test alone do not meet this gate. If a check fails, skips required coverage or cannot run, report the work as incomplete with the command, cause or missing prerequisite, and log location. A failed or blocked full gate does not prohibit a checkpoint commit when the fast checks pass.

When a broad check fails outside the changed flow, keep the result red until you establish its cause. Inspect the first failure and run a focused reproduction. If you suspect an existing failure, compare with the unchanged base in a separate prepared checkout. Do not loop over the full suite hoping for a green result, weaken assertions or disable required checks. Report whether the cause is confirmed, unresolved, or tied to the change.

## Save recovery

For browser save flows with retries or persisted drafts, check these paths in focused tests and review before the full verification run:

- A request commits but its response is lost: retries, navigation and reload preserve the original payload and submission key.
- A confirmed rejection permits correction without silently accepting an older saved payload as success.
- Late replies preserve newer drafts, stay within their session and do not navigate an unmounted form.
- Storage read, write and cleanup failures leave a safe recovery path; cleanup errors do not hide a confirmed save.
- A conflict preserves corrections and offers an explicit exit. Only the user's discard action removes the conflicting draft; a new save flow gets a fresh submission key.

## Run the checks

`scripts/verification/<component>.sh [step]` is the one entrypoint, for agents and for CI. It brings up what the step needs and runs it in the tooling container. With no step it runs them all in order. Full verification and single steps stop at the first failure. The `pre-commit` group prepares tools once per component or package and collects all check failures. Setup failures block that group’s checks.

| Script | Steps |
| --- | --- |
| `backend.sh` | `codegen`, `build`, `vet`, `format`, `lint`, `test`, `test-shard INDEX TOTAL` |
| `frontend.sh [--package frontend\|admin]` | `install`, `codegen`, `lint`, `format`, `typecheck`, `test`, `build` for each package, then `e2e` (user app) |

The `codegen` step compares regenerated OpenAPI or client files in a temporary directory and leaves working files unchanged. It reports the regeneration command when it finds drift. The backend test gate bypasses Go's result cache so Postgres tests execute on every full verification run.

Backend CI runs `test-shard INDEX 4` in four jobs with separate databases. Each shard discovers the current top-level route tests, fuzz targets and examples, sorts their names, and takes every fourth name. Subtests stay with their parent. Shard 1 also tests every other package once.

Local `test` and full verification still run `go test ./...` without sharding. To check CI shards locally, run `(for shard in 1 2 3 4; do scripts/verification/backend.sh test-shard "$shard" 4 || exit; done)`. Never run shards at the same time against one stack: route tests share database state.

Only `test`, `test-shard` (the backend) and `e2e` need the database; every other step starts just its tooling container. Lint, typecheck and unit tests run against the bind-mounted source, so they never need a rebuild. `e2e` rebuilds the `web` image, because the app runs from a built image with no hot reload: a source edit reaches a running app only through a rebuild. `scripts/bootstrap-worktree.sh` copies the gitignored env files and starts only the tooling containers when the worktree is created. It does not start the database; the verification steps that need it start it on demand. Confirm any database ships the extension before trusting a test failure, with `docker compose exec db psql -U cardstack -d cardstack -tAc "select 1 from pg_available_extensions where name = 'vector'"` printing `1` (without it the migration fails with `extension "vector" is not available`).

The frontend `test` step is the only step under the host-wide lock in `scripts/verification/lib.sh` (`serialized`): concurrent worktree runs queue and print `waiting for another worktree's run to finish...`, and run unlocked where `flock` is missing (macOS). Queuing three runs cost about 30 s over running them at once (190 s vs 160 s).

The first run on a machine pulls images and takes several minutes; a warm run adds a few seconds of image checks. For a direct focused test that needs Postgres, first run `docker compose up -d --build --wait db backend-tools`, then run `docker compose exec backend-tools go test ./internal/adapters/db/postgres/... -count=1`. Do not rely on bootstrap to start the database. The `DB_*` values the tests read are already set in `backend-tools`.

If Docker is unavailable, fall back to a Postgres 18 with the `vector` extension reachable through the `DB_*` variables of `backend/.env.example`; the schema relies on PostgreSQL 18's native `uuidv7()`, so an older major version does not work.

## Server probes

Use this procedure when diagnosis needs a probe on a server, including a user-run probe over SSH.

1. Verify the target host, running container, source revision, runtime and CPU type. Agree on the allowed requests and side effects before making live calls; keep the probe read-only unless the user approves writes or paid operations.
2. Define the workload before choosing the request cap: include setup/listing requests, phase order, inputs, concurrency and shared or separate client limiters. Match the failing client's HTTP behavior and network where relevant. The cap must reach the suspected failing phase; a shorter successful run does not rule it out.
3. Set a total request budget and deadline; count setup calls, retries and redirects. Check the cap and error cancellation locally before the live run. Stop scheduling requests on the first error and account for requests already in flight.
4. Run independently of the SSH session. For Docker, use a named detached container without `--rm`; retain its logs and exit status until collection. After a disconnect, inspect that same run before starting another. If its result is lost, report it as unknown and get approval before repeating live requests.
5. Collect the final exit status, request count, phase and first failure before cleanup. Report the verdict with the tested workload and omitted behavior; a bounded pass is not proof that the full workflow will pass.

## Frontend: driving a headless browser (Playwright) for manual UI verification

In the stack, `frontend-tools` already carries the browser: drive it with `docker compose exec -w /workspace/frontend frontend-tools node script.mjs` against `http://web:3000`. The rest of this section is for a session outside the stack, such as a cloud sandbox with its own browser.

`frontend/package.json` declares `playwright` (plain library, not `@playwright/test`) as a devDependency, pinned to an exact version (no `^`) matching the Chromium build baked into this box's base image. Run `bun install` in `frontend/` and then `import { chromium } from "playwright"` resolves normally — no absolute-path import workaround needed, and no `playwright install` should ever be run (that would try to re-download a browser that's already provided).

This split follows from what the environment actually provisions vs. what a project must declare itself:

- **Environment-level** (baked into the base container image, not `scripts/setup-environment.sh` — grep it, it doesn't mention Playwright): the Chromium *binary* at `PLAYWRIGHT_BROWSERS_PATH=/opt/pw-browsers`, plus a global `playwright` CLI/library under `/opt/node22`. This exists purely so re-downloading a ~300MB browser per project is unnecessary.
- **Project-level** (this repo's job, same as any other npm dependency): the `playwright` *npm package* itself. Global npm installs are not on Node's module resolution path (no `NODE_PATH` is set on this box), so a bare `import { chromium } from "playwright"` from `frontend/` only resolves if `frontend/package.json` declares it and `bun install` has run.

The pinned version must match the pre-installed browser revision, or Playwright will refuse to drive it. Check compatibility with:

```sh
cat /opt/node22/lib/node_modules/playwright/node_modules/playwright-core/browsers.json  # chromium revision this Playwright build expects
ls /opt/pw-browsers                                                                     # chromium revision actually on disk
/opt/node22/bin/playwright --version                                                    # the globally pre-installed Playwright version
```

Pin `frontend/package.json`'s `playwright` devDependency to that same version. `chromium.launch()` (default options) then finds and drives `/opt/pw-browsers/chromium-<revision>/chrome-linux/chrome` directly — no `executablePath` override needed once the installed version matches.


## Frontend: end-to-end authentication (Playwright and Clerk)

The e2e layer signs in through the real Clerk development instance (ADR-0015), never a stub of Clerk or of the API's identity endpoints. Two things in `frontend/e2e/support/clerk-auth.ts` do it, both on `@clerk/testing/playwright`: `clerkSetup()` runs once in `e2e/global-setup.ts` and fetches a Testing Token (it lets the run past Clerk's bot protection), and every signed-in spec calls `signInAsTestUser(page)`, which attaches that token to the page and redeems a one-time sign-in token minted for the test user, so the session is real and the API verifies its bearer token like any other. `sign-in.spec.ts` is the thin proof of the form itself: the happy path through Clerk's real sign-in form (`signInThroughForm`, also used by the two redirect-after-login specs in `auth.spec.ts`) and one key failure, a wrong password. Other specs only need a session, so they skip the form. API stubs (`page.route` on `/collections`, `/inventory`) stay where a spec needs deterministic data: the stubs answer, the real token authenticates.

| Name | Kind | Where it comes from |
| --- | --- | --- |
| `CLERK_SECRET_KEY` | GitHub secret | The development instance's secret key (Clerk dashboard, API keys). Mints the Testing Token and the sign-in token. A production key (`sk_live_`) is refused by `clerkSetup`. |
| `E2E_CLERK_USER_EMAIL` | GitHub secret | The dedicated test user's email, created in the development instance by `scripts/clerk-setup.sh` (a `+clerk_test` address, which never sends mail and accepts the code `424242`). |
| `E2E_CLERK_USER_PASSWORD` | GitHub secret | That user's password, from the same wizard run. Only the form-based specs type it. |
| `VITE_CLERK_PUBLISHABLE_KEY` | GitHub variable | The development instance's publishable key (public). `clerkSetup` derives the instance's Frontend API from it; the build bakes it into the app. `e2e.yml` falls back to the development instance's public key when the variable is absent. |

`scripts/clerk-setup.sh` stores all four in GitHub and writes the local values (it keeps the secret key in `backend/.env`).

**Skip and fail behaviour.** Without all three secrets the tests tagged `@signed-in` (the sign-in specs and every spec that signs in) skip with a reason that names the missing variables, and `global-setup.ts` does not call Clerk. The guest specs run exactly as before. This is what happens on fork and Dependabot pull requests, which GitHub gives no secrets: the E2E job still runs there for the guest specs (it falls back to placeholder Clerk values for the API) and only the sign-in specs skip. To keep a misconfigured repository from going green with no sign-in run, `e2e.yml` sets `E2E_REQUIRE_SIGN_IN=true` on pushes and same-repo pull requests; with it set, missing credentials make the signed-in specs fail naming the missing variables (never values). A wrong secret fails loudly in the global setup.

**Run it locally.** `scripts/verification/frontend.sh e2e` seeds the stack's database, rebuilds the `web` image and runs the suite from `frontend-tools` against `http://web:3000`: no development server. The API reads the Clerk development instance (`CLERK_SECRET_KEY`, `CLERK_ISSUER`) from `backend/.env`, which the stack loads when it exists (placeholders otherwise, so the API still boots). The stack names its own origins in the API's `APP_CLIENT_URLS` (`http://web:3000`) and `ADMIN_CLIENT_URLS` (`http://admin:3001`); the development instance accepts them. Put `VITE_CLERK_PUBLISHABLE_KEY`, `E2E_CLERK_USER_EMAIL`, `E2E_CLERK_USER_PASSWORD`, `CLERK_SECRET_KEY` and `CLERK_ISSUER` in `frontend/.env`: `playwright.config.ts` loads it, and the script bakes the publishable key into the app. `CLERK_ISSUER` must match the instance the secret key belongs to — the compose placeholders (`sk_test_placeholder`, `placeholder.clerk.accounts.dev`) make the suite skip the signed-in specs with a message naming the variables, not fail in the browser. Without the secrets the signed-in specs skip. To narrow a run, pass Playwright's own arguments through `docker compose exec -w /workspace/frontend -e PLAYWRIGHT_BASE_URL=http://web:3000 frontend-tools bunx playwright test e2e/home.spec.ts --project=chromium`.

The wrong-password test creates a disposable Clerk development user for each attempt, including retries, and deletes only that user in teardown. It never uses the shared user's email for a failed password. An interrupted process or a lost creation response can leave a disposable user behind; check the development instance if creation or cleanup fails. Never delete users by email prefix.

The origin `http://web:3000` is not a secure context, which only `localhost` is; Clerk logs a notice about its cookie suffix and carries on. A spec that needs a secure browser API would need a Chromium flag.

**What needs what.**

- Guest specs run without Clerk credentials, but the app only leaves its loading state once clerk-js loads, so they need the publishable key and a network path to Clerk.
- Seeded backend (`backend/internal/adapters/db/postgres/testdata/e2e_seed.sql`, and the real API): `catalog-browse.spec.ts`, `catalog-search.spec.ts` and `breadcrumbs.spec.ts`. They assert the seed's Series, Expansion Sets and cards. The rarity, category and tag filters in `catalog-search.spec.ts` are signed-in specs, because the API locks them for a Guest.
- Stubbed data, no seed: `catalog-guest-lock.spec.ts` (guest; its stub applies the API's guest lock), `shared-collection.spec.ts` (guest; stubs the shared-page API and reaches `/s/...` by client navigation from `/`, because a direct load runs the route loader server-side where browser stubs do not apply), `catalog-infinite-scroll.spec.ts` (signed in, since a Guest never loads past page 1, except the legacy `?page=` spec), the signed-in suites of `app-shell`, `home`, `not-found`, `auth` and `inventory-infinite-scroll`, and `card-scanning.spec.ts` (signed in, with the match, Collection, catalog and bulk-update calls stubbed). The signed-in ones still need the real Clerk instance, and the API running with the same instance so it accepts the token for the calls the specs do not stub.
- Real Clerk instance, real API, no stub: `sign-in.spec.ts` (it opens Collections through the API) and the account-page step of `seo.spec.ts`.

**No secret in artifacts.** The HTML report is uploaded when CI fails, so the signed-in specs run in their own untraced `chromium-signed-in` project, selected by tagging the describe `SIGNED_IN_TAG` (the sign-in helpers throw in an untagged test), and the form helper types credentials through `evaluate`, never `fill()`. The reasoning is in the header of `frontend/e2e/support/clerk-auth.ts`. The one residual is the test user's email in `clerk.signIn`'s own error text; GitHub masks secret values in the job log.

## Seed data for manual verification

Loading `e2e_seed.sql` (`docker compose run --rm seed`) is the quickest way to get rows. Ticket 04's full ingestion (`go run ./cmd/ingest-pokemon-asia`, no flags) scrapes all four Series and can take hours. When you need real rows to manually sanity-check a catalog feature (not a full pre-merge verification), ingest one small Expansion Set instead:

```
go run ./cmd/ingest-pokemon-asia -set SVAL
```

To backfill listing-derived Expansion Set fields (e.g. the Expansion Set cover image) on existing rows without crawling any cards, use `go run ./cmd/ingest-pokemon-asia -sync-expansion-sets` (optionally with `-set`/`-series`).

With no `R2_*` variables set the ingester logs a warning and skips image hosting, so this needs no credentials; catalog image addresses stay empty. See `docs/agents/deployment/images.md` for the settings.

`SVAL` is a small set (~23 cards) — fast enough for quick iteration. Reserve the full multi-series scrape for when a ticket's acceptance criteria actually require verifying against the complete four-Series dataset.
