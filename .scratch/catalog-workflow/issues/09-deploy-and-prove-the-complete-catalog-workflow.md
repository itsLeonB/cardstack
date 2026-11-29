# 09: Deploy the complete catalog workflow

**What to build:** Deliver the full Admin-started whole-catalog flow in the accepted worker environment: Asia, Collector fallback, independent asset work, and safe embedding submit/wait/collect. An operator can use it without a terminal sequence and can follow the supported restart and upgrade procedure.

**Blocked by:** 04 — Add Collector fallback without human waits; 05 — Host series logos and Expansion Set covers; 08 — Collect batches automatically and update scanning.

**Status:** ready-for-agent

### Operational delivery

- [ ] Compose the completed stages into the final whole-catalog workflow with the agreed runtime dependencies. Do not add a stage picker, schedule, automatic Admin-edit trigger, pause or cancel control.
- [ ] Supply the accepted deployment configuration for one restarted Go worker, durable Postgres access, required image tools and the persistent browser profile. Missing prerequisites must fail clearly rather than create a run that appears healthy but cannot execute.
- [ ] Verify the validated upgrade method against an open workflow in the composed feature. Preserve workflow history, submission uncertainty and active-run admission across supported restarts and deployment changes.
- [ ] Keep secrets and browser state out of status responses and artifacts. Preserve existing manual command usability without letting them bypass active-workflow or paid-submission protections.
- [ ] Document start, progress inspection, failed-only retry, blocked-source handling, uncertain-job resolution, restart, safe upgrade, and recovery limits. Do not promise cross-machine failover or permanently challenge-free capture.

### Full-flow proof and handback

- [ ] Run a bounded full-flow scenario through the Admin API and real worker/Postgres with controlled external services. Include missing Asia content, Collector fallback, source takeover with preserved identity/visibility/logo, independent asset failure, current-image embeddings and final issue counts.
- [ ] Stop the worker during active work and a provider wait, then recover it. Prove completed work stays complete, one active run remains authoritative, and uncertainty cannot create a new paid submission without approval.
- [ ] Exercise the actual Admin screen for the complete flow, including disabled creation plus the active link, progress, errors, failed-only retry and uncertainty review. Keep UI proof focused on distinct browser behavior rather than duplicating backend contract tables.
- [ ] Run affected tests and fast checks through the shared verification scripts and the full required component checks before merge. Report failed or unrun checks, exact validation evidence and remaining limits; do not claim production deployment merely from a local successful run.
- [ ] Retain the original approval boundary. Prepare and verify rollout without changing a live environment or making paid/live scraping calls unless the user separately authorizes those operations.
