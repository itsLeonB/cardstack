# 03: Track image readiness and fallback

**What to build:** For safely linked source records, an Admin can see whether each source image is usable and hosted. The catalog can keep a working Collector image while obtaining an Asia image without confusing image source with metadata ownership.

**Blocked by:** 02: Remember source records.

**Status:** ready-for-agent

**Spec coverage:** User stories 9, 21, 22, 23, 24, 25, 27, 28, 30, 31, 32 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Implement per-source readiness and fallback through the production image path. Do not claim the whole catalog run now skips every Final Card; that is the next slice.

- [ ] Persist image origin, validation and successful-hosting evidence independently from canonical metadata ownership. Tie hosting proof to the same validated image version.
- [ ] Validate fetched bytes as a decodable image and reject known placeholders using local checks. A URL, owner label or legacy hosted key alone must not establish valid Asia provenance.
- [ ] Expose the real readiness states and selected fallback in the existing Admin Card/workflow experience. An Asia-metadata Card using a Collector image stays non-Final.
- [ ] For an Asia record without a usable image, try a safely linked Collector fallback without transferring metadata ownership. For a Collector Card, prefer a safely matched Asia record and image when available.
- [ ] Keep the current working image until the preferred image has been validated and successfully hosted. A failed PUT or image fetch must not erase the working fallback.
- [ ] Preserve creator provenance and permitted Asia metadata takeover; a confirmed Asia link can correct the unprotected displayed number without replacing the internal Card ID. Do not overwrite protected Admin metadata or photos.
- [ ] Keep image-edit revisions, pending-upload protections and delayed-write checks effective. Network work must not let a stale image result overwrite a later Admin edit.
- [ ] Use the production image command/workflow path with real Postgres and controlled image/storage adapters to prove valid, placeholder, missing, failed-hosting and concurrent-Admin cases. No paid image-model calls run.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
