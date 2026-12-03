# 05: Host series logos and Expansion Set covers

**What to build:** Existing Series and Expansion Set assets gain durable hosting and visible progress in the Admin workflow. Failed logos or covers can be retried without blocking Card images or later scanning work.

**Blocked by:** 02 — Run missing-card-image hosting from Admin.

**Status:** resolved

### Asset behavior

- [x] Add Series-logo and Expansion Set-cover work using current hosting, pre-sizing, key and display-fallback conventions. Reuse catalog rows already available; do not require new ingestion code to demonstrate this slice.
- [x] Keep their work and outcomes independent from Card-image completion. A failed logo or cover must not become a global prerequisite for supported Card work.
- [x] Persist progress and safe item errors and show them in the existing Admin run view. Skip valid completed work and preserve successful assets across restart.
- [x] Apply the shared five-total-attempt policy to ordinary temporary errors and allow failed-only retry. Recheck current asset ownership and eligibility before a delayed write.
- [x] Preserve Source metadata, useful Collector-only logos, Published settings and the existing logo/cover fallback while hosting derived assets.

### Verification

- [x] Extend the real-worker/Postgres harness with controlled object-store and image-tool inputs. Cover an already hosted asset, a missing asset, a failed asset beside successful Card work, and restart/retry without repeating completed work.
- [x] Retain required image validation and pre-sizing checks at their current contract owner rather than duplicating them as workflow-internal assertions.
- [x] Keep the existing manual image-tool entry points compatible with shared active-workflow protections. Verify in the accepted tooling environment, not a hand-provisioned host setup.

## Answer

Resolved on `t3/host-series-logos-expansion-covers`, based on integration `7fce9b70`. The existing Admin run now hosts committed Series logos and missing Expansion Set covers with independent saved outcomes, safe counts/errors, five-total-attempt retry and failed-only recovery. Card work can finish while an asset fails. Restart retains completed Cards, logos and covers, including a successfully hosted original whose pre-sizing must retry. Current row locks and eligibility checks protect later Admin changes; hosting keeps Source metadata, Published and Collector-only logos.

The worker and manual commands share real source hosting, content-hashed key/upload and vips pre-sizing units. Both manual asset commands now share active-workflow protection. The worker embeds committed WebP files, and both shared tooling and the non-root runtime image contain actual vips tools. DBOS Patch preserves the old Card-only history path and stable version/executor/names. No ingestion prerequisite or stage picker was added.

Acceptance, exact checks, red-green evidence, runtime proof and limits (report removed). Full backend verification, including race tests, and full Admin verification, including 114 tests, pass. The user-app consumer typecheck, all changed YAML, real image-tool checks and non-root runtime conversion pass. The latest integration tip `2823b85f`, including ticket 03, is merged. A real-worker test also proves assets for Series and Sets created during Asia ingestion, including failed-source retry, before finalization.

Cookie persistence and exact saved-wait deadline proof remain accepted, unproved limits. No live calls, paid calls, deployment, browser visual check or full user-app e2e ran. Parent owns integration, push/PR decisions and stack/worktree cleanup.
