# 07: Reopen changed identity decisions

**What to build:** An Admin can revisit a saved match or non-match when its evidence changes. A source record changing its accepted identity cannot silently change the Card that people own.

**Blocked by:** 06: Resolve source identity.

**Status:** ready-for-agent

**Spec coverage:** User stories 38, 39, 40 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Do not perform an implicit Card Merge or reinterpret a different printing as the old Card. Existing Cards stay usable while the suspect observation waits.

- [ ] Allow an Admin to reopen a saved positive or negative decision with the prior evidence and current observation visible. Retain decision history and avoid recreating an already-resolved review on an unchanged rerun.
- [ ] Hold an observed change to a linked record’s Expansion Set or non-equivalent card number before changing accepted Card identity. Equivalent numeric formatting such as 1 and 001 does not itself require a new review.
- [ ] Keep the accepted Card link and protected canonical values from being overwritten by an unreviewed observation. Resolve corrections or different-Card outcomes only through the permitted confirmed paths.
- [ ] Reject stale or conflicting review submissions after another Admin edit, source observation or merge has changed their evidence.
- [ ] If resolution requires combining two existing Cards, show that a guarded Card Merge is required rather than bypassing that operation.
- [ ] Prove reopening, unchanged reruns, material changes, formatting-only changes and concurrent decisions through the Admin/worker/Postgres feature seam. No paid provider or live source calls are required.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
