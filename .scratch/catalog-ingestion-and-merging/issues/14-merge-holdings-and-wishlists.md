# 14: Merge holdings and wishlists

**What to build:** An Admin can merge a confirmed duplicate pair used by Collections, binders and wishlists while preserving the recorded quantities and every Slot.

**Blocked by:** 13: Preview and merge unreferenced Cards.

**Status:** ready-for-agent

**Spec coverage:** User stories 56, 57, 58, 68 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Extend the existing guarded merge. Trade, scan and embedding cases remain blocked until their own handling is implemented; mixed unsupported references cannot slip through.

- [ ] Combine Inventory Entries by Collection and canonical Card, adding recorded quantities without losing copies or violating uniqueness. Three plus two remains five.
- [ ] Preserve every binder Slot, its location and its canonical Card. Derive binder quantities from Slots instead of double-counting both Slots and pre-merge inventory totals.
- [ ] Combine duplicate wishlist requests by adding quantities rather than keeping only the larger request.
- [ ] Handle overflow, constraint failures and concurrent holdings changes by aborting or deferring the whole affected merge, not truncating values or partially moving references.
- [ ] Update the existing Admin preview with aggregate supported impacts and keep private holdings hidden. Preserve ownership, Collection capacity semantics and the base merge’s source/image evidence.
- [ ] Keep guards for every still-unsupported reference class and paid job. A mixed pair either merges completely with all supported data or remains unchanged.
- [ ] Prove end-to-end confirmation with colliding Inventory Entries, multiple binder Slots and wishlist rows, plus injected transaction failure and a concurrent holdings edit, through real Postgres.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
