# 12: Resolve retired Card IDs

**What to build:** A saved internal Card ID can resolve to its surviving Card across catalog navigation and Card commands, without weakening existing access checks. This prepares compatibility before any merge starts retiring IDs.

**Blocked by:** 01: Open Cards by ID.

**Status:** wontfix

**Decision:** Saved Card-ID links do not exist in production yet, so retired-ID compatibility is not needed. Do not add an alias table or retired-ID resolution. Card Merge work must still move stored holdings, wishlist, binder, Trade and feedback references to the surviving Card safely.

**Spec coverage:** User stories 66, 68, 71 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Add and exercise the resolution contract; do not expose an unsafe retirement operation or implement a Card Merge in this slice. Controlled persisted alias fixtures are input to the read/command contract tests, not proof that a merge ran.

- [ ] Provide persistent retired-to-surviving Card identity resolution for the production read and command paths that consume Card IDs, not just the detail page.
- [ ] Keep the resolved Card’s Published, actor ownership and authorization checks effective. Resolution must not expose an unpublished Card or allow a caller to act on another person’s Collection.
- [ ] Opening a retired Card-ID link displays the canonical Card and uses its stable identity for subsequent first-party navigation and commands.
- [ ] Prevent cycles, self-links, conflicting resolution and reuse of a retired ID for a different Card. Define safe already-resolved behavior instead of repeatedly redirecting a request indefinitely.
- [ ] Handle batched input that resolves to the same canonical target without arbitrary last-row overwrites; contradictory mutations fail safely rather than corrupt quantities.
- [ ] Keep old set-and-number public links retired. Internal-ID resolution is not bookmark compatibility for the removed number-based routes.
- [ ] Prove catalog reads and representative holdings, wishlist, binder, Trade and feedback command contracts through their real production paths with persisted alias fixtures and ownership controls.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
