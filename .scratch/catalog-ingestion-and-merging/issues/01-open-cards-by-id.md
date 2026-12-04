# 01: Open Cards by ID

**What to build:** A catalog user can open every Card by its stable internal ID, including Cards that will later share a printed number. All first-party links use that identity instead of a set-and-number lookup.

**Blocked by:** None (can start immediately).

**Status:** ready-for-agent

**Spec coverage:** User stories 65, 67, 71 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Do not change source identity, remove number uniqueness, or introduce retired-ID mappings in this slice.

- [ ] Provide ID-based Card lookup and a working Card detail page through the existing catalog interface, with unchanged Game, print-edition and Published scope.
- [ ] Migrate all first-party Card links, navigation and generated contracts to internal IDs. Preserve ordinary browsing, search, scan results and Admin navigation.
- [ ] Retire old set-and-number public links deliberately and update tests that assert that old contract; do not retain a hidden ambiguous number-based fallback.
- [ ] Keep existing authentication, guest access and unpublished-content rules effective for direct ID lookup and navigation.
- [ ] Prove the full read path with catalog HTTP checks and affected frontend route/end-to-end checks. This is a complete usable ID-link slice, not a schema-only expansion.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
