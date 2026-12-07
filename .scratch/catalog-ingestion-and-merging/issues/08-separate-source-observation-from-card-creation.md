# 08: Separate source observation from Card creation

**What to build:** Existing imports use separate observation, identity-assessment and Card-write code while preserving current behavior and source scope. The next slice uses that separation to defer new Cards until repairs finish.

**Blocked by:** 04: Skip Final Cards; host ready images; 06: Resolve source identity.

**Status:** ready-for-agent

**Spec coverage:** User stories 10, 18, 34 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** This is a behavior-preserving preparation slice, not the combined repair-first workflow. Keep new code in use by existing production callers. Add no public flags or staging APIs solely for tests or a future caller. Internal method names and decomposition remain implementation choices.

- [ ] Read the shared ingestion Save operation and all its callers. Separate source observation and identity assessment from canonical Card insertion only as far as repair-first ordering requires, using the same matching policy in existing imports.
- [ ] Preserve observed versus accepted identity, saved matches and non-matches, reused-number checks, required comparison evidence and metadata validation. Preserve review/retry holds without temporary Cards, and keep confirmed source links and image evidence intact.
- [ ] Preserve transactional owning-set/write locks and current-state checks. An assessment must not authorize a later write after identity, review or Admin state changes; the eventual write must recheck current state. Preserve error handling and atomicity.
- [ ] Keep source-only manual commands and durable imports working through their real production paths. Retain filters, dry-run/admission protections, Published behavior, creator provenance and metadata/image ownership guards without accessing another source.
- [ ] Verify the refactor through existing production import paths with controlled adapters and compose Postgres. Cover a safely linked existing Card, an eligible new Card and an unresolved record without a Card; retain focused ownership and image-version proof. Do not expose private assessment results solely to tests.

Ticket 09 owns shared listings, deferred creation and the repair-before-create feature case. Ticket 10 completes workflow outcomes and acceptance coverage. Ticket 11 owns cross-step partial-failure completion and full Restart reporting; add no separate progress engine.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
