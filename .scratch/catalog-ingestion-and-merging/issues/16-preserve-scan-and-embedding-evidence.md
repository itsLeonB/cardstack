# 16: Preserve scan and embedding evidence

**What to build:** A confirmed merge can preserve scan feedback, valid embeddings and completed batch evidence. A pair with unfinished paid work waits without blocking unrelated eligible merges.

**Blocked by:** 13: Preview and merge unreferenced Cards.

**Status:** ready-for-agent

**Spec coverage:** User stories 52, 63, 68, 69 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Extend the existing guarded operation. Do not cancel or resubmit provider work, invent vectors, add a new embedding model, or bypass a still-unsupported reference guard.

- [ ] Preserve scan feedback and its photo/owner associations while referring to the surviving Card. Keep private photo permissions unchanged.
- [ ] Keep valid catalog and user-supplied embeddings associated with their actual image and model. Do not retain an unrelated catalog vector just because it belonged to the surviving row.
- [ ] Handle canonical embedding uniqueness collisions and completed batch associations without discarding original request/image/result evidence or leaving orphaned references.
- [ ] Block the affected merge while a job, result collection or result application remains unfinished or unresolved. A provider reporting completion is not sufficient if paid outputs have not been safely applied.
- [ ] Preserve known job IDs, unknown-acceptance safeguards and later result lookup. No duplicate-detection or merge test may invoke a real paid provider.
- [ ] Show paid-work deferral and supported evidence impacts in the existing Admin preview, while allowing unrelated pairs to proceed.
- [ ] Prove feedback migration, valid/invalid image-vector cases, colliding completed batch history, unfinished collection and uncertain provider acceptance with real Postgres and controlled provider adapters.
- [ ] Keep all reference guards composable: the operation must reject mixed data it still cannot preserve, not claim that this slice alone handles holdings or Trade references.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
