# 04: Skip Final Cards; host ready images

**What to build:** Routine catalog work skips known Final source records. A validated image awaiting hosting is hosted without fetching its source metadata again, and unfinished source records remain eligible even without a Card.

**Blocked by:** 03: Track image readiness and fallback.

**Status:** ready-for-agent

**Spec coverage:** User stories 13, 14, 15, 16, 19, 20, 21, 29, 45, 72 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Keep the initial eligibility change bounded. Shared repair-before-discovery ordering and cross-step partial-failure reporting land in their own later slices.

- [ ] Derive Final eligibility from a confirmed Asia source record plus validated, successfully hosted Asia image evidence. Never infer it from metadata labels or a nonempty canonical image key.
- [ ] Known Final records cause no routine detail-page or source-image freshness fetches. Remove the refresh-all path for those Cards without adding a new explicit or periodic freshness feature.
- [ ] Validated unhosted images receive hosting-only work; an upload retry does not refetch the same source detail page. A valid Collector image does not prevent a separate check for a preferred Asia record.
- [ ] Trust saved validation and hosting proof on normal runs. Preserve existing independent Admin upload and maintenance responsibilities rather than dropping them with the Final filter.
- [ ] Include unlinked retryable source records in unfinished work. Records waiting only for Admin review remain visible but do not repeat source ingestion.
- [ ] Read only the identity, readiness and comparison data needed for selection rather than loading whole raw source pages for every Card.
- [ ] Show skipped, hosting-only and unfinished work truthfully in the Admin workflow. Preserve repeated non-Final availability checks as allowed behavior, not a failed-only retry guarantee.
- [ ] Prove Final request suppression and hosting-only recovery through the production workflow/worker/Postgres seam using controlled request observations. Include unproven legacy readiness and a held source record without a Card.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
