# 09: Deploy the complete catalog workflow

**What to build:** Deliver the full Admin-started whole-catalog flow in the accepted worker environment: Asia, Collector fallback, independent asset work, and safe embedding submit/wait/collect. An operator can use it without a terminal sequence and can follow the supported restart and upgrade procedure.

**Blocked by:** 04 — Add Collector fallback without human waits; 05 — Host series logos and Expansion Set covers; 08 — Collect batches automatically and update scanning.

**Status:** resolved

**Current outcome:** Accepted as local implementation, proof and rollout preparation only, not deployment. Independent acceptance (report removed) passes fresh race and pinned-image runtime checks, including clean stops, different-default-hostname retained-profile recreation and daemon crash restart. Only the approved local container seccomp exception applies; production sandbox support, TLS, roles, volume ownership and cloud restart remain unproved and require separate approval. Repair evidence (report removed) preserves earlier failures. Cookie persistence and the exact saved-wait deadline remain accepted, unproved limits.

### Operational delivery

- [x] Compose the completed stages into the final whole-catalog workflow with the agreed runtime dependencies. Do not add a stage picker, schedule, automatic Admin-edit trigger, pause or cancel control.
- [x] Supply the accepted deployment configuration for one restarted Go worker, durable Postgres access, required image tools and the persistent browser profile. Missing prerequisites fail clearly. Accepted for local delivery and unapplied cloud preparation only: runtime proof uses the approved container-only seccomp exception with Chrome sandbox ON; live graph import/plan, production security, TLS, least-privilege roles, volume ownership and cloud restart remain unproved rollout prerequisites.
- [x] Verify the validated upgrade method against an open workflow in the composed feature. Preserve workflow history, submission uncertainty and active-run admission across supported restarts and deployment changes.
- [x] Keep secrets and browser state out of status responses and artifacts. Preserve existing manual command usability without letting them bypass active-workflow or paid-submission protections.
- [x] Document start, progress inspection, failed-only retry, blocked-source handling, uncertain-job resolution, restart, safe upgrade, and recovery limits. Do not promise cross-machine failover or permanently challenge-free capture.

### Full-flow proof and handback

- [x] Run a bounded full-flow scenario through the Admin API and real worker/Postgres with controlled external services. Include missing Asia content, Collector fallback, source takeover with preserved identity/visibility/logo, independent asset failure, current-image embeddings and final issue counts.
- [x] Stop the worker during active work and a provider wait, then recover it. Prove completed work stays complete, one active run remains authoritative, and uncertainty cannot create a new paid submission without approval.
- [x] Exercise the actual Admin route at the spec's approved route-test seam: disabled creation/active link, progress, errors, failed-only retry and uncertainty review pass in the actual router/query-client tests. Stronger authenticated browser-engine/visual proof: **NOT RUN**. This closes the approved UI contract, not an authentication claim; no auth bypass or new seam was added.
- [x] Run affected tests and fast checks through the shared verification scripts and the full required component checks before merge. Report failed or unrun checks, exact validation evidence and remaining limits; do not claim production deployment merely from a local successful run.
- [x] Retain the original approval boundary. Prepare and verify rollout without changing a live environment or making paid/live scraping calls unless the user separately authorizes those operations.

## Answer

Resolved within the approved local delivery scope. The independent review (report removed) checks the actual diff and connected code, final backend gate (`302.509s` routes), unchanged Admin `117/117`/consumer/generation/IaC inputs and earlier workflow overlay. Fresh API/worker/Postgres race tests and the exact rebuilt production worker image pass. The image retains a usable profile after direct Go and normal Docker stops on different default hostnames; actual worker SIGKILL triggers tini `137` and daemon ALWAYS restart. No profile lock deletion, hostname workaround, copied workflow or production test seam was added.

The composed proof (report removed) owns fixed-stage outcomes, preserved catalog identity/reference/visibility/provenance, independent failures, current vectors, failed-only retry, uncertainty and admission across process deaths and the supported open-history sequence upgrade. The approved actual Admin route seam passes; authenticated browser proof is not claimed.

This answer does not authorize deployment or a production security exception. Keep live sandbox/TLS/roles/volume/restart checks, cookie/deadline limits and historical failures explicit. The parent owns resource cleanup and final branch review. [Map decision](../map.md#decisions-so-far).

## Comments

Final review repairs pass new full component gates, the supported open-history sequence upgrade and the rebuilt worker-image lifecycle with the latest additive migration. Fresh actual Admin route coverage includes manual uncertainty before a run. The new results supplement, not rewrite, earlier failures and limits. Both review axes, repair response, commands and limits (report removed). Parent fresh recheck and cleanup remain pending; production approval remains absent.
