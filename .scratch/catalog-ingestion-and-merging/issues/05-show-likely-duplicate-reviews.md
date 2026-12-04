# 05: Show likely-duplicate reviews

**What to build:** An Admin can inspect likely cross-source duplicates before they become extra Cards. Source ingestion holds suspect observations and shows their evidence while unrelated Cards continue.

**Blocked by:** 03: Track image readiness and fallback.

**Status:** ready-for-agent

**Spec coverage:** User stories 6, 7, 33, 34, 35, 36, 37, 41, 42 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Deliver a complete read-only review queue and ingestion hold. Do not add review resolution or merge existing Cards in this slice.

- [ ] Identify likely candidates only within the correct Expansion Set using local image similarity or reused card numbers. Names can support other evidence but cannot trigger a candidate alone.
- [ ] Use valid saved embeddings only when both images and models have suitable existing vectors; otherwise use local comparison. Add no Gemini calls for deduplication.
- [ ] Calibrate comparison on operator-confirmed S10b/S8a duplicates and similar but distinct promo designs. Distinguish candidate generation from approval: similar Champion, Finalist and Top 4 images can be candidates but cannot auto-merge.
- [ ] Hold suspect source records without creating temporary Cards. New records may create Cards only after required checks establish that there is no likely candidate; failed or unavailable comparisons do not count as no match.
- [ ] Cache reusable comparison evidence by image version where needed so each new candidate does not force another source-image download for already-ready Final records.
- [ ] Show the held records, source identities, printed numbers, images, reasons and pending counts in the Admin app. Keep the display read-only until the resolution slice.
- [ ] Do not inject raw upstream HTML or expose private holdings. Keep source-link and image access within existing validation and authorization rules.
- [ ] Prove hold-versus-create outcomes, missing-image holds, same-name false evidence and no automatic shared-number merge through the real ingestion seam. Verify that pending reviews do not fail or block unrelated work.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
