# 15: Merge Trade references

**What to build:** A confirmed identity-only merge can proceed for Cards in Trades, including locked Trades, without changing the agreed printed Cards, quantities, source Collections or acceptances.

**Blocked by:** 14: Merge holdings and wishlists.

**Status:** ready-for-agent

**Spec coverage:** User stories 59, 60, 68 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Extend the same merge transaction and preview, not the Trade rules or a new merge command. Scan and embedding guards remain until their handling is available.

- [ ] Move Trade references to the canonical Card and coalesce colliding rows where needed, preserving trade side, total quantity and source Collection meaning.
- [ ] Preserve locked acceptances and the same printed offer after an identity-only merge. Do not unlock the Trade, require re-acceptance or substitute another printing as a shortcut.
- [ ] Keep the Trade lifecycle and subsequent execution valid after the merge, with the preserved Inventory Entries and source Collections from the preceding slice.
- [ ] Serialize against relevant Trade/holdings changes and fail atomically if the accepted offer cannot be preserved. Do not silently lose offered quantities on a uniqueness collision.
- [ ] Expose aggregate Trade impact and blocked reasons through the existing Admin preview without expanding access to private participant data.
- [ ] Prove open and locked Trades, colliding same-source-Collection rows, distinct source Collections, subsequent Trade execution and failure rollback through the production merge path with real Postgres.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
