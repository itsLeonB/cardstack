# 06: Resolve source identity

**What to build:** An Admin can resolve an unlinked source record as the same Card, a different Card, or still unresolved. Distinct printed designs can coexist with the same name and number and remain reachable by Card ID.

**Blocked by:** 01: Open Cards by ID; 05: Show likely-duplicate reviews.

**Status:** ready-for-agent

**Spec coverage:** User stories 7, 30, 31, 34, 35, 36, 38, 53 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Resolve unlinked source records only. If both records already belong to different Cards, do not reassign references or pretend they have merged; retain the decision and require the later guarded Card Merge path.

- [ ] Provide authenticated Admin actions and UI for confirming an existing Card link, declaring a different Card, or leaving a review pending. Recheck current evidence and source identity under the write lock.
- [ ] Persist confirmed matches and confirmed non-matches so reruns reuse them. A positive decision links the actual source record and does not invent an alias from its printed number.
- [ ] Allow a reviewed distinct Card to share a printed number within an Expansion Set. Remove the corresponding storage and caller uniqueness assumptions only once ID-based read paths are in place.
- [ ] Keep distinct Champion, Finalist and Top 4 prints separate even when their names and displayed numbers match. Use their distinct identity and evidence; do not manufacture replacement printed numbers just to satisfy an old constraint.
- [ ] Keep safe exact-number auto-linking limited to non-reused, unambiguous cases. Preserve owning-set serialization so two concurrent source arrivals do not create duplicate Cards after printed-number uniqueness is removed.
- [ ] An approved Asia link to a Collector-only Card can apply permitted metadata and display-number takeover while retaining the existing internal ID, creator provenance and protected Admin edits.
- [ ] When a proposed same-Card decision encounters two existing Cards, expose that a Card Merge is needed and refuse direct source reassignment that would strand holdings or bypass merge guards.
- [ ] Prove same/different/pending decisions through the Admin command and ingestion paths with real Postgres, concurrent arrival, repeated approval, unauthorized access and shared-number cases. Keep public visibility rules intact.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
