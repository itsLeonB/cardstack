# Catalog workflow

Status: design and validation plan confirmed by the user; no product implementation or final engine adoption approved. The validation spike has not run.

## Goal

Assess how to run the existing Go catalog commands as one recoverable workflow: ingest-pokemon-asia, ingest-tcgcollector, host-images, host-series-images, embed-catalog and collect-embeddings. A durable workflow engine is a candidate, not a requirement by itself.

## Confirmed requirements

1. After a worker crash, recover automatically and retain completed work rather than requiring the operator to rerun commands.
2. Start runs manually only. Scheduled refreshes and automatic Admin-edit triggers are outside the first version. Existing unrelated Admin behavior stays unchanged.
3. A failed card image must not block unrelated cards. Successful cards may continue to stages whose prerequisites they meet; failed items wait for retry.
4. Start runs and inspect failures through the Admin app, not only a CLI or an engine dashboard. See requirement 15 for the agreed controls.
5. Prefer the existing Postgres plus a Go worker. Add a separate workflow service only if its benefit justifies the added operations.
6. Each run covers the whole catalog. Skip existing Pokémon Asia metadata; for existing TCG Collector data, check whether Pokémon Asia now has it and replace it when available. Preserve existing record identities and Admin metadata, plus the visibility and logo rules in requirement 13. Reuse current Source matching; do not guess when identities are ambiguous.
7. Changed catalog images must replace old hosted images and regenerate embeddings within the selected run; existing presence alone does not establish freshness. For an existing Pokémon Asia row, skip metadata updates but still check its source image for changes.
8. Prefer no workflow-library subscription; propose paid features only if a clear benefit justifies them.
9. One hosted worker that the host automatically restarts is enough initially. Cross-machine automatic takeover is not required.
10. Keep Admin-edited metadata. Replace only an updated upstream image and regenerate its embeddings; otherwise warn without changing that row. Image replacement does not transfer metadata ownership.
11. An updated image means the upstream version changed since the last check, not merely that it differs from an Admin-uploaded photo.
12. A genuine Cloudflare challenge marks only TCG Collector blocked; independent work on available data continues. Show that state in Admin and allow a later retry. Do not wait for a person as the normal workflow path.
13. Asia takeover keeps existing record IDs, Published settings and useful Collector-only logos. Replace content in place; do not delete and recreate Cards or Expansion Sets.
14. Allow only one active whole-catalog workflow. Disable creation while it is active and show a link to view it. Enforce this in the backend too, not only the Admin UI.
15. The first Admin screen needs Start, progress and errors, and Retry failed. Pause and cancel controls are outside the first version. Retry targets only failed or blocked work, not successful work.
16. Retry ordinary temporary failures up to five total attempts with backoff. When no work can proceed, finish with issues and expose the remaining failures for manual retry. This limit does not authorize blind retries of ambiguous paid submissions.
17. An uncertain Gemini submission requires Admin review before submitting those Cards again. Try best-effort reconciliation, show the uncertainty, and require explicit approval before risking another charge. Unrelated work continues. Keep this submission guard across later runs and ordinary Retry failed actions; a new run must not bypass it.
18. For an Admin-edited Card without a previous upstream-image baseline, the first check records a baseline and warns without replacing the Admin photo. Only a later upstream image change can qualify for automatic replacement.

## Existing domain rules

- CURRENT CODE, TO CHANGE: Source ownership, not a general primary-source override, controls updates. Pokémon Asia runs first and supplies most rows; each Source keeps the rows it last updated, and Admin edits retain ownership. ADR-0021 records that original decision. The user now wants Pokémon Asia to replace TCG Collector content, with protected Admin metadata and a changed-image exception. GLOSSARY.md records the new domain rule, and ADR-0021 links to this draft so its original text is not mistaken for the new design.
- Published describes Expansion Set visibility, not image or embedding readiness. A workflow must not silently redefine it. See GLOSSARY.md.
- ADR-0018 already records asynchronous provider batch jobs and rerunnable submit/collect commands. It also records duplicate paid work from concurrent submitters as a known limit. Research must distinguish existing durability from missing orchestration.

## Design confirmation

The user confirmed the complete shared design and DBOS OSS validation plan. An explicit Admin Start or Retry failed action starts catalog workflow work; automatic Admin-edit triggers are outside the first version. No product implementation or final engine adoption is approved. Next proposed work: a small DBOS recovery and deployment validation spike, under separate execution scope.

## Derived safety rules

- A run is complete once every selected item has either finished its required stages or has a visible terminal failure/blocked outcome after its retry policy. A missing image blocks that Card's embedding, not other Cards. Series logos and set covers have their own outcomes and do not block scanning for ready Cards.
- Re-check failed work against current Source ownership and image versions when an operator retries it. Do not apply stale decisions from an old run over later Admin changes. A result for an old image version must not mark the current image embedded.
- Admin review of an uncertain submission must resolve it deliberately, by confirming an existing provider job or explicitly approving a possible duplicate charge. An ordinary failed-item retry is not that approval.

## Proposed technical direction

Use Go services as durable work steps, not a shell wrapper around command exit codes. Reuse existing parsing, Source identity matching, image hosting, vector checks and batch persistence; preserve partial successes. Separate saved per-item outcomes from aggregate command logs so Admin can inspect and retry failures.

DBOS Go OSS is the leading candidate to validate now that the user accepts one automatically restarted worker and prefers no subscription. Keep workflow history in Postgres, use durable waits for external batch polling, and bound per-item work so a failure does not block unrelated Cards. This is a recommendation, not a final engine choice. River core remains a job-queue alternative if the work reduces to independent durable jobs; avoid writing our own workflow engine. River Pro is a paid alternative only if its benefit justifies a subscription.

## Validation before adoption

- Verify the selected DBOS Go release and the repo's Go version, schema permissions and Postgres connection mode. Prove restart recovery and a safe code-upgrade path without requiring commercial features.
- Kill a test worker before and after mocked Gemini submission and local recording, during collection, and during an image-version change. Test one failed image alongside successful Cards; prove retries do not redo completed work.
- Verify Admin start/status/retry APIs and server-side single-active-run enforcement. Keep secrets, raw input and private data out of workflow status responses.
- Prove a deployment can run the browser with its persistent profile and the image tooling. A real Cloudflare challenge must produce a durable blocked-source result rather than leave the workflow waiting on a person.
- Check Gemini submission idempotency/reconciliation from primary sources. Do not claim that a checkpoint or local lock makes arbitrary remote calls exactly once.

## Browser evidence

Normal pages no longer falsely trigger challenge waits (dbc70018, 7d205bc9), and a partial live refresh ran without a warning. Genuine interstitials still pause for a person in the current command; visible Chrome and its persistent profile remain. The requested workflow changes that case to a blocked-source result while independent work continues. See [the recorded fix and live check](../tcgcollector-ingestion/issues/09-challenge-detection-matches-interstitial.md).

## Research and advice

- Go durable execution comparison: [research/go-durable-execution.md](research/go-durable-execution.md). Initial research is complete; its manual-recovery baseline does not meet the user's confirmed automatic-recovery requirement by itself. Engine selection remains open.
- Independent advisor recommends evaluating River Pro workflows first, with DBOS OSS as the strongest alternative if supervised single-worker restart recovery suffices. River Pro is paid; DBOS distributed recovery has a separate commercial boundary. Neither option removes ambiguity after an external submission. This advice predates the user's new Source precedence requirement and is not a final decision.
- Read-only code investigation completed: current progress is saved in catalog rows, hosted keys, batch records and embeddings, not one workflow history. Series image work does not block card scanning. TCG Collector requires a visible browser or saved pages and can wait for a human challenge. Provider acceptance before local batch recording remains a duplicate-cost crash window. Changes to hosted image bytes do not currently invalidate existing embeddings; the user now requires changed-image regeneration.
- Source evidence includes ADR-0018; backend/internal/domain/service/embedding_service.go (submitBatch, collectBatch, storeBatch); backend/internal/domain/repository/embedding_repository.go (ListPendingCards, CreateBatch, Upsert); backend/internal/adapters/ingestion/pokemonasia/host_missing.go (HostMissingImages); backend/internal/adapters/ingestion/tcgcollector/browser_source.go (pace); and backend/internal/domain/service/card_admin_service.go (ConfirmImage). The research delegate's source map remains in its handback; these findings are design inputs, not fixes approved by the user.

## Gemini submission evidence

The follow-up found a user-defined display name, but no documented idempotency key or name-uniqueness guarantee for asynchronous embedding batches. Listing is a best-effort reconciliation aid, not proof that an ambiguous create failed. The adapter currently passes nil submission config and attempts input-file deletion after create errors. The design must save intent before calling Gemini, attach a stable correlation name, retain inputs while acceptance is ambiguous, and avoid automatic resubmission unless an explicit duplicate-cost policy permits it. See the [primary-source follow-up](research/go-durable-execution.md#gemini-submission-idempotency-follow-up).

## Approval boundary

The research and design phase is complete. The user confirmed the design and validation plan, not product implementation or final engine adoption. Do not implement the workflow, add product dependencies, change runtime settings, or record a final engine decision without approval for that work.
