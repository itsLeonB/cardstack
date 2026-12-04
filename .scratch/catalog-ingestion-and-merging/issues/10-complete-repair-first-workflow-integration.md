# 10: Complete repair-first workflow integration

**What to build:** Admin can see repair-first catalog outcomes through the existing workflow. Manual commands retain their source scope, and existing saved source steps remain usable with the combined flow.

**Blocked by:** 09: Share discovery and repair first.

**Status:** ready-for-agent

**Spec coverage:** User stories 10, 11, 12, 17, 23, 24, 25, 30, 32, 42, 43, 44, 50, 51 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Complete the runner/Admin integration and acceptance cases for ticket 09's production flow; do not build a second coordinator. Ticket 09 must already preserve saved-step compatibility when it changes execution. Ticket 11 adds cross-step partial-failure completion and full persisted-state Restart reporting, not permission to break existing runs until then.

- [ ] Show repair, takeover, new-Card, skipped and pending-review outcomes in the existing authenticated Admin workflow. Keep metadata and image ownership distinct, retain Published behavior, and expose neither raw provider details nor private holdings.
- [ ] Verify source-only manual commands through their production entry points. Prove that filters, dry-run/admission rules and shared identity/image protections still apply without silently invoking the other source. Fix gaps in shared code rather than add another ingestion policy.
- [ ] Complete missing readiness/priority cases through the production workflow harness: Final detail/image skips, hosting-only work without repeated metadata, all three Asia-first/fallback branches, retained usable Collector images, review holds and protected Admin edits. Reuse existing fixtures and proof from earlier slices; add no duplicate full-feature suite or test-only public seam.
- [ ] Prove that an existing saved Asia or Collector source-step checkpoint reaches the production combined flow without stranding the run. Keep run identity, admission/dispatch ownership, live-worker protections and embedding checkpoints intact. Preserve independent worker protocol tests; full failure/restart recovery belongs to ticket 11.
- [ ] Retain ticket 09's listing, ordering and idempotency proof, then run affected backend/Admin/manual-command checks through repository verification entry points. Report failed or skipped checks honestly; no check may invoke a real paid provider or replace production mutations with injected seeding steps.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
