# 06: Refresh changed card images safely

**What to build:** A whole-catalog run checks upstream Card-image versions, skips unchanged work, and replaces a hosted image only when the agreed policy permits it. Admin sees protected-image warnings and changed-image work without losing metadata edits or making an old embedding appear current.

**Blocked by:** 02 — Run missing-card-image hosting from Admin.

**Status:** ready-for-agent

### Image freshness

- [ ] Persist a reliable last-observed upstream-image version separately from the currently hosted image and its version. Track enough source identity to distinguish upstream observations from an Admin-uploaded photo; do not use difference from that photo as proof of an upstream update.
- [ ] Check source images even when their Asia metadata is skipped. Detect changed bytes at an unchanged URL and avoid treating a URL change alone as proof of changed content; use a reliable revision or content fingerprint.
- [ ] For an Admin-edited Card with no previous upstream baseline, save the first observation and warn without replacing its photo. An unchanged upstream version leaves that photo and metadata alone; a later qualifying change may replace the image while retaining Admin metadata ownership.
- [ ] Record hosted-image version changes and invalidate old embedding readiness. Existing vectors must not make the new hosted image appear embedded, and an old image result must not become the current image's completion.
- [ ] Skip unchanged completed image work. Preserve valid catalog availability; do not add an atomic whole-catalog publication boundary or change an Expansion Set's Published setting.

### Race and retry safety

- [ ] Recheck current Source ownership and image version before applying delayed hosting or retry results. Preserve an intervening Admin change instead of replaying a stale mutation decision.
- [ ] Persist protected-image warnings, failures, skips and version outcomes for the Admin run view. Failed-only retry targets the current eligible version rather than repeating a successful previous version.
- [ ] Make the version and freshness rules reusable by subsequent embedding work and existing image-changing production paths. Do not add an automatic workflow trigger to Admin edits.

### Verification

- [ ] Extend the primary feature harness with first Admin baseline, unchanged upstream/different Admin photo, later source change, same-URL changed bytes, changed-URL unchanged bytes, and a delayed result after an Admin edit.
- [ ] Prove stale embeddings are no longer presented as current for a replaced image, while unaffected Cards remain available. Use real database eligibility and public outcomes, not a mocked freshness repository.
- [ ] Seed existing Source ownership directly to exercise this slice independently; it does not depend on the new Asia or Collector workflow tickets.
