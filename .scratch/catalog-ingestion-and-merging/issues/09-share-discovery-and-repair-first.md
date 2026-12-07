# 09: Share discovery and repair first

**What to build:** A production catalog run shares source discovery, repairs eligible existing Cards across both sources, and then adds genuinely new Cards. Previously unknown Asia records can upgrade safely matched Collector Cards without another whole-source search for each Card.

**Blocked by:** 08: Separate source observation from Card creation.

**Status:** ready-for-agent

**Spec coverage:** User stories 11, 12, 17, 18, 23, 24, 25, 30, 34, 42, 51 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Implement normal repair/discovery ordering through the shared ingestion module and a real durable-run caller. Reordering the two whole-source imports does not satisfy this ticket. Ticket 10 completes Admin outcomes and remaining integration coverage; ticket 11 adds cross-step partial-failure completion and full Restart reporting.

## Shared discovery and repair

- [ ] Use one logical paginated listing pass per source per run and share its results across existing-Card repair and new-Card discovery. Keep bounded retries, source pacing and narrow eligibility reads. Do not reuse an earlier run's listing snapshot or scan a whole source for each Card.
- [ ] Find newly available Asia records before targeted repairs and resolve them through the shared identity policy. A new source record is not necessarily a new Card. Repair eligible existing Cards across both sources before inserting genuinely new Cards during this run; observing source records or establishing required set metadata must not insert temporary Cards.
- [ ] Apply the agreed branches: Asia without a usable image checks Asia then safely matched Collector fallback; Collector with a working image seeks Asia while retaining its fallback; Collector without a usable image tries Asia then Collector. Retain the existing internal Card ID and creator provenance during takeover, and preserve Admin protections and Published behavior.
- [ ] Reuse Final-skip, hosting-only and review-only eligibility. A validated observation awaiting hosting must not repeat source-detail ingestion. Keep ambiguity and missing required evidence held without another Card; pending reviews must not stop unrelated safe work.
- [ ] Apply deferred creates through the shared write policy with current-state rechecks under the owning-set/write locks. Reuse a concurrently established safe Card link or hold a conflict rather than create another Card from a stale assessment. Wire the flow into the existing runner without stranding saved source-step checkpoints; keep scheduling and embedding checkpoints in that runner.

## Production-path proof

- [ ] Start with one failing feature case through the existing Admin catalog-workflow HTTP/worker/Postgres harness. Controlled listings contain a newly available Asia record safely matching an existing Collector Card and a genuinely new record listed first. Prove repair/takeover before new-Card insertion through observable adapter interactions and persisted results, not private hooks or test steps that perform the asserted writes.
- [ ] Get that case passing through the production combined flow. Prove that both sources share their listing results across repair/discovery, that a later run performs fresh discovery, and that repeated runs preserve Card identity without duplicate creation. Retain the existing source-only command protections and readiness tests rather than reproduce the whole feature at every layer.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
