# 01: Open Cards by ID

**What to build:** A catalog user can open every Card by its stable internal ID, including Cards that will later share a printed number. All first-party links use that identity instead of a set-and-number lookup.

**Blocked by:** None (can start immediately).

**Status:** done

**Spec coverage:** User stories 65, 67, 71 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Do not change source identity, remove number uniqueness, or introduce retired-ID mappings in this slice.

- [x] Provide ID-based Card lookup and a working Card detail page through the existing catalog interface, with unchanged Game, print-edition and Published scope.
- [x] Migrate all first-party Card links, navigation and generated contracts to internal IDs. Preserve ordinary browsing, search, scan results and Admin navigation.
- [x] Retire old set-and-number public links deliberately and update tests that assert that old contract; do not retain a hidden ambiguous number-based fallback.
- [x] Keep existing authentication, guest access and unpublished-content rules effective for direct ID lookup and navigation.
- [x] Prove the full read path with catalog HTTP checks and affected frontend route/end-to-end checks. This is a complete usable ID-link slice, not a schema-only expansion.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.

## Comments

Implemented in `8af53b14`. Standards and Spec reviews found no issues. Frontend unit tests, backend and Admin gates passed. Browser tests passed 106/107, including the Card read path; the mobile guest overflow failure passed alone on both this branch and unchanged main, so its cause remains unresolved and the full browser gate remains red.
