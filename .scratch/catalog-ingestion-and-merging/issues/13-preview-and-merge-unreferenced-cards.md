# 13: Preview and merge unreferenced Cards

**What to build:** An Admin can preview and confirm a same-print Card Merge for a pair without user, scan or embedding references. It preserves source evidence and protected values, retires the duplicate ID and records a repair history.

**Blocked by:** 06: Resolve source identity.

**Decision:** Follow ticket 12's `wontfix` decision: do not add aliases or retired-ID resolution. Keep the retired Card ID in repair history only. Stored references must still move safely; this slice refuses unsupported references.

**Status:** done

**Spec coverage:** User stories 53, 54, 55, 61, 62, 64, 68, 70 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** This first merge slice must refuse any reference class it cannot yet preserve. Source records, source-image evidence, review decisions and repair history are handled here; holdings, Slots, wishlists, Trades, scan feedback, embeddings and embedding batches remain explicit blockers until their slices land.

- [x] Expose an authenticated merge preview and confirmation path in Admin, including source evidence, survivor choice, aggregate reference impacts and clear blocked reasons. Do not reveal private owner identities or holdings details.
- [x] Require confirmed same-print identity and the correct Game, print edition and Expansion Set. Similarity, a matching name or shared printed number alone cannot authorize a merge.
- [x] Prefer the uniquely eligible Asia-created Card as survivor; otherwise require an explicit Admin choice. Do not choose the oldest ID as a fallback.
- [x] Preserve an Admin-edited record over unprotected values even if it retires. For conflicting Admin edits prefer the Asia-created survivor, otherwise the Admin-selected survivor, and retain retired values as evidence.
- [x] Preserve canonical creator provenance, source-record links, source numbers and valid image state. Recheck ownership, evidence and current references under consistent transaction locks after preview.
- [x] Atomically move supported source/review associations and store before/after repair evidence with the retired ID. A stale, self, conflicting or repeated request must not partially apply or duplicate an already-completed merge.
- [x] Refuse unsupported references and any unfinished or unresolved paid work; do not delete first and rely on cascading foreign keys. A rejected merge leaves all state unchanged.
- [x] Prove preview-to-confirm, metadata/image guards, idempotency, authorization, stale preview and rollback through the Admin command path with real Postgres. Include a successful unreferenced pair and rejection fixtures for every unsupported class.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
