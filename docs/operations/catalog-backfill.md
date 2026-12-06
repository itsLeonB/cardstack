# Rehearse a source backfill and duplicate cleanup

Use this procedure on disposable compose data before you request production approval. Follow [ADR-0030](../adr/0030-card-identity-is-independent-of-source-numbers.md) and [ADR-0031](../adr/0031-card-ingestion-repairs-persisted-source-and-image-state.md). This procedure does not authorize production migration, source validation, ingestion or cleanup.

## Prepare and preview source evidence

Build one JSON manifest per Expansion Set. Use real source record IDs from saved evidence, never a printed number as a record ID. Record the printing proof in `evidence`; only set `samePrintConfirmed` after you check that proof. The 16 operator-confirmed energy pairs cover S10b Collector 094–101 and S8a Collector 031–038. Their test fixtures use controlled source IDs, not production IDs.

Use this manifest shape, replacing the sample IDs and source reference with your compose fixture evidence:

```json
{
  "backfill": {
    "expansionSetId": "00000000-0000-4000-8000-000000000001",
    "links": [{
      "cardId": "00000000-0000-4000-8000-000000000002",
      "source": "pokemon-asia",
      "upstreamId": "saved_source_record_id",
      "number": "DAR",
      "referenceUrl": "https://asia.pokemon-card.com/saved_reference",
      "imageUrl": "",
      "evidence": "saved_printing_proof_reference",
      "samePrintConfirmed": false
    }]
  },
  "merges": []
}
```

Run these steps from the repository root:

1. Start tooling with `scripts/verification/backend.sh build`, then migrate the disposable database with `docker compose up --build migrate`.
2. Save the manifest under `.scratch/`, then run `docker compose exec backend-tools go run ./cmd/catalog-backfill -manifest /workspace/.scratch/backfill.json`.
3. Check every `ready`, `held` and `linked` item, plus the saved source reviews in `backfill.sources`. Copy `backfill.version` into the manifest’s `backfill.previewVersion` only after you approve that exact plan.
4. Apply ready source links with `docker compose exec backend-tools go run ./cmd/catalog-backfill -manifest /workspace/.scratch/backfill.json -apply-backfill`. Held entries stay unchanged. Preview again before another application; completed links report `linked` and create no extra rows.
5. Validate images through the controlled ingestion adapters, then preview merges through the Admin workflow. Confirm only pairs with printing proof and no blockers. Rerun both ingestion paths afterward.

Set `IMAGE_BASE_URL` to your compose image host when you need hosted image URLs in merge previews. Progress logs use stderr; JSON uses stdout.

The command refuses database targets other than compose’s `db:5432/cardstack` with user `cardstack`. It also refuses Railway processes and `APP_ENV=production`. It does not load `.env`, fetch source pages, validate images, host images, submit paid jobs or apply merges. Merge previews save repair evidence but move no references. To include pairs, put objects with `card_a_id`, `card_b_id` and optional `survivor_id` in `merges`; the output includes survivor choices, aggregate reference counts and paid-work blockers.

Source backfill adds identity links and an evidence history only. It does not change Card metadata, ownership or images. All new image provenance stays `unknown`, including Cards with legacy hosted keys. Routine ingestion must produce validation and hosting proof before a Card qualifies as Final. Existing source links or unresolved reviews cannot be reassigned through backfill; use the Admin review or merge flow. Changed Card or source evidence invalidates the preview.

Neither a historical ingestion failure nor matching names/tags proves printing identity. Keep all 54 historical failures held until you have record-specific evidence. Champions Festival and Champion/Finalist/Top 4 candidates need the same proof as other Cards. Do not infer approval from energy fixture results.

## Verify the rehearsal

Run the [repository verification gates](../agents/testing.md) against the final source. The feature check is `docker compose exec backend-tools go test ./internal/adapters/http/routes -run 'TestCatalogBackfill|TestCatalogWorker|TestCatalogImageReadiness|TestCatalogResolve|TestCardMerge' -count=1 -v`. Keep logs outside commits; report failed and skipped checks, including signed-in browser tests.

The fixed energy fixture logs initial validation separately from routine reruns. It measures source detail and image requests, not production speed. Protected images with unknown provenance remain non-Final; do not count them as Final request savings. Initial broad production validation remains unmeasured and needs separate approval.

## Request separate production approvals

Do not use this compose-only command as a production procedure. Request each approval below with the target environment, exact revision, evidence manifest, operator and stop conditions:

| Approval | Required evidence before execution | Stop conditions |
| --- | --- | --- |
| Schema migration and source backfill | Reviewed migration SQL, backup and restore check, source IDs, printing proof, unknown provenance report and fresh preview | Wrong environment, missing backup, stale evidence, conflicting links, unexpected row counts or lock failures |
| Source/image validation or ingestion | Approved source scope, request budget, provider settings, Admin image protections and retry plan | Unexpected source access, lost working images, hidden partial failures, unknown paid acceptance or budget breach |
| Duplicate cleanup | Approved same-print pairs, survivor choices, current aggregate reference impacts, completed rehearsal and green required gates | Stale preview, changed holdings or Admin state, unresolved paid work, missing reference evidence or failed Published/reference-preservation checks |

Defer only the affected pair when paid work remains unresolved. Preserve provider job IDs, result receipts and unknown-acceptance warnings; never cancel or resubmit paid work to permit a merge. Retain before/after repair evidence for manual repair. Automatic unmerge and retired-ID lookup are not available. The operator kept issue 12’s retired-ID exclusion for this work. A `ready-for-agent` label is never execution approval.
