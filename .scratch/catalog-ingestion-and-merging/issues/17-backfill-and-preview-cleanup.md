# 17: Backfill and preview cleanup

**What to build:** An operator can prepare an evidence-backed source/image backfill and duplicate-cleanup plan, see what is safe or blocked, and rehearse it against controlled data before requesting production execution.

**Blocked by:** 07: Reopen changed identity decisions; 11: Finish good work despite failures; 15: Merge Trade references; 16: Preserve scan and embedding evidence.

**Status:** ready-for-agent

**Decision:** Keep issue 12’s retired-ID exclusion, as confirmed during this implementation. Do not add aliases or retired-ID lookup. Preserve stored references through Card Merge; this overrides the retired-ID acceptance text in the parent spec for this slice.

**Spec coverage:** User stories 73, 74, 75 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Deliver the tooling, previews and non-production rehearsal only. No production migration, live source validation, ingestion, deployment or cleanup is authorized by this ticket.

- [ ] Provide a controlled, idempotent way to establish legacy source-record identity and image provenance without assuming that ownership labels or a hosted key prove Final state.
- [ ] Preview proposed links, unknown provenance, pending reviews, survivor choices, reference impacts and paid-work blockers before any application. Ambiguous records remain held; none of the 54 historical failures is force-linked merely because it failed.
- [ ] Use the 16 operator-confirmed S10b/S8a energy pairs as evidence-backed fixtures. Keep Champions Festival and other candidates subject to the same printing-identity proof; matching name/tags alone do not authorize a merge.
- [ ] Rehearse backfill and approved merge application through the production interfaces on compose data. Rerun both ingestion paths afterward and prove that known merged source records do not create another Card.
- [ ] Cover the complete readiness/review matrix, partial failure and same-run Restart, an existing saved source-step case, concurrent Admin/holdings changes, stored-reference preservation, Published checks and protected image state.
- [ ] Include mixed holdings, Slots, wishlists, locked Trades, scan feedback and completed embedding evidence in the final rehearsal. Keep unresolved paid jobs deferred and preserve unknown-acceptance warnings.
- [ ] Measure request reductions on a fixed representative fixture after the backfill. Report initial broad validation work separately and make no unmeasured production speedup claim.
- [ ] Run the required final backend, Admin and user-app verification gates and relevant authenticated end-to-end checks on the integrated source. Report skipped or failed checks and retain useful evidence.
- [ ] Document the separate approvals and stop conditions for any future production migration/backfill, validation run and cleanup. Do not execute those steps or treat a ready-for-agent label as approval.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
