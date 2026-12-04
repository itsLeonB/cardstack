# 08: Share discovery and repair first

**What to build:** A catalog run shares source discovery, repairs eligible existing Cards, and then adds genuinely new Cards. Previously unknown Asia records can upgrade safely matched Collector Cards without another whole-source search for each Card.

**Blocked by:** 04: Skip Final Cards; host ready images; 06: Resolve source identity.

**Status:** ready-for-agent

**Spec coverage:** User stories 11, 12, 17, 18, 23, 24, 25, 30, 34, 42, 51 from Source-aware Card ingestion and safe duplicate merging. Follow ADR-0030 and ADR-0031.

**Scope guard:** Implement normal repair/discovery ordering through the shared module. The next slice adds cross-step partial-failure completion and full restart reporting; do not build a separate progress engine here.

- [ ] Use one logical paginated listing pass per source per run and share its results across existing-Card repair and new-Card discovery. Keep bounded retries and source pacing; one pass is not a promise of one HTTP request.
- [ ] Find newly available Asia source records during that pass, resolve identity before applying them, and process existing-Card repair before genuinely new Card creation.
- [ ] Apply the agreed branches: Asia without a usable image checks Asia then Collector; Collector with a working image seeks Asia while retaining its fallback; Collector without a usable image tries Asia then Collector.
- [ ] Reuse the Final-skip and hosting-only behavior. A validated observation awaiting only hosting or review must not become another metadata crawl.
- [ ] Use saved source identity and review decisions for both normal imports and new discovery. Hold ambiguity and missing required evidence rather than create an unsafe extra Card.
- [ ] Keep source-only manual command intent and shared safe write rules. Do not make a source-limited command silently launch the other source or bypass existing dry-run/admission rules.
- [ ] Show repair, takeover, new-Card, skipped and pending-review outcomes in the existing Admin workflow while preserving metadata/image ownership and Published behavior.
- [ ] Extend the main feature harness to execute the production combined flow with controlled source pages. Prove shared listings, ordering, idempotency and a new Asia link to an existing Collector Card without manufacturing writes in injected test steps.

No production execution is authorized. Follow the parent spec and repository verification rules; preserve all safety conditions outside this slice.
