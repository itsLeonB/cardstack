# 01: Validate DBOS OSS recovery and worker hosting

**What to build:** A small, repeatable validation that shows whether one automatically restarted Go worker can run the catalog workflow on Postgres without a required subscription. Demonstrate saved progress, provider waits, partial failures, and a safe workflow-code upgrade before adopting an engine.

**Blocked by:** None (can start immediately).

**Status:** ready-for-agent

### Recovery and compatibility

- [ ] Record the exact DBOS OSS release and verify compatibility with the repo's Go version, Postgres connection mode, schema permissions, and accepted single-worker operating model. Identify any paid feature the proposed design would require rather than silently enabling it.
- [ ] Run a real worker against real Postgres in the shared compose environment. Stop and restart it during active work and a durable provider wait; prove completed steps remain complete and eligible unfinished work resumes.
- [ ] Combine a failed item with successful items and prove independent progress. Use controlled external responses, not a mocked workflow engine or database.
- [ ] Demonstrate a safe upgrade with an open workflow, including the applicable version-matching or patching rules. The method must support adding catalog stages without abandoning old work or relying on a commercial upgrade feature.
- [ ] Control a mock provider acceptance followed by a lost response or process death. Show why this remains uncertain and document how the feature will require review rather than claiming exactly-once remote effects.

### Hosting and evidence

- [ ] Prove the proposed worker environment starts the existing browser with a persistent profile and the required image tools. Reuse recorded normal-page and genuine-challenge input; do not scrape live sites or evade a challenge to pass this validation.
- [ ] Keep the evaluation isolated from product adoption. Do not wire a production workflow, change live runtime settings, introduce a paid dependency, or replace the current commands as part of this ticket.
- [ ] Publish repeatable commands, observed results, deployment requirements, the recommended upgrade method, cleanup steps, and limits. Use committed isolated fixtures that the worker's own database connections can observe.
- [ ] If a required guarantee fails, report the attempted operation and exact blocker and stop. Downstream work stays blocked; do not substitute another engine or build a custom one without approval.
