# Database-transfer fixes for issue 10

The ingestion identity checks, binder page preload and Admin Card display read transferred unused source pages. The fixes change those queries, not Card identity, source rules or app responses. The [app-flow measurements](app-transfer-findings.md) contain the full flow-by-flow classification; this file records the ingestion and final Admin checks.

## Measured results

These counts measure PostgreSQL-to-client bytes on the local Compose stack, not HTTP response sizes, production usage or monthly Neon billing. Each before/after pair uses the same fixture and connection settings. No live scraping, paid calls, production writes or production catalog restart occurred.

| Flow | Fixture | Before bytes | After bytes | Result |
| --- | --- | ---: | ---: | --- |
| Pokémon Asia save | 100 Cards in one Expansion Set; 20,480 raw bytes per Card | 2,077,791 | 29,686 | Confirmed waste, fixed |
| TCG Collector save with an image-source change | 100 Cards in one Expansion Set; 20,480 raw bytes per Card | 2,079,786 | 29,701 | Confirmed waste, fixed |
| Binder page | 100-Card catalog; nine occupied Slots; 20,480 raw bytes per Card | 192,001 | 7,619 | Confirmed waste, fixed; app-flow fixture |
| Admin Card display | One matched Card with 20,480 raw bytes; another set checks identity scope | 21,612 | 1,106 | Confirmed waste, fixed; retained query regression fixture |

The Admin fixture above adds summary values that the earlier app-flow sweep did not use. Its before count differs from the sweep's 21,557 bytes. Compare each row only with its own after count. The richer retained binder regression receives about 8,100 bytes; it does not use the exact summary values from the app-flow sweep.

## Reproduction and cause

The byte counters wrap pgx connections at `net.Conn.Read`. Setup and migrations run outside the measured save/query windows. The local connections disable TLS. Counts include PostgreSQL protocol framing; they do not estimate compressed storage size.

The ingestion fixtures reduce to one matched Card and one unrelated Card. Pokémon Asia receives 43,309 bytes with two Cards and 22,549 with one. Collector receives 43,344 bytes with two and 22,564 with one. Both two-Card cases fail the 40,000-byte limit twice; both one-Card controls pass. The final 100-Card regressions keep that limit.

The ranked hypotheses were a full-column identity read, another read during Update, or connection setup overhead. Selecting identity columns and loading only the match removes the set-size growth without changing the update or connection. This confirms the identity read as the cause. The measured reduction does not establish its share of the reported 17.16 GB monthly usage.

`CardRepository.ListIdentitiesInSet` selects only `id`, `local_id` and `created_by`, with the requested row locks and transaction context. Asia and Collector keep their numeric, textual, ambiguous-identity and number-width checks. They load the matched full Card before writes. Collector also uses the identity query for its preflight list. Image observations use one locked batch of identity and image-source fields; only Cards whose images need updates trigger full-row reads. The worker's direct/session connection and execution lock remain unchanged.

The batch-observation review regression covers 100 held Cards with 20,480 raw bytes each. With no image changes, transfer falls from 2,092,479 to 11,668 bytes and SELECTs fall from 101 to one. With one image change, transfer falls from 2,092,624 to 33,405 bytes and SELECTs fall from 101 to two. Both cases fail twice before the fix and pass twice after it; the test also checks stored raw, metadata ownership and hosted-image fields. A full reload remains in `saveCard`, including unchanged-image saves that return a complete Card.

The binder query omits only `Card.Raw` from its preload. Admin `GetCard` now calls `CardRepository.FindForDisplay`, which omits only `Raw` and keeps both identity predicates. Locked Admin writes and image operations still use the full-row repository methods. No generic CRUD behavior changes.

## Flow classification

The app sweep measured catalog browse/name search, Card summary lookup, Collections including their informal deck label, Master Inventory, binder pages, wishlists, scan candidate hydration and Admin browse/detail/edit query boundaries. The app-flow report records returned rows, selected data, SELECT counts and bytes for each flow.

- Confirmed waste: ingestion identity reads, binder Card preloads and Admin display lookup; all fixed
- Justified at the measured query boundaries: catalog summaries and counts, inventory quantities, wishlist quantities, batched scan candidate summaries and full-row Admin read-modify-write
- Unverified: browser request sequences, cross-request repeated reads, complete scan inference and a separate playing Deck flow; this checkout has no separate Deck repository, service or entity

No repeated-read defect was confirmed in the measured app repository calls. The binder keeps four batched SELECTs rather than adding a Card query per Slot. Ingestion still checks current identities for each locked save; it no longer transfers unrelated full Cards for that check.

## Checks

The following commands ran on the shared local PostgreSQL 18/pgvector stack. A query against `pg_available_extensions` printed `1` for `vector`.

| Command | Exit | Evidence |
| --- | ---: | --- |
| `docker compose exec backend-tools go test ./internal/adapters/ingestion/pokemonasia -run TestAsiaSaveCardTransferDoesNotIncludeUnrelatedSourcePages -count=1 -v` | 1 before fix | 2,077,791 bytes exceeded the limit |
| Same Asia command with `-count=2` after fix | 0 | 29,686 bytes on both runs; matching source page preserved |
| `docker compose exec backend-tools go test ./internal/adapters/ingestion/tcgcollector -run TestCollectorCardTargetTransferDoesNotIncludeUnrelatedSourcePages -count=1 -v` | 1 before fix | 2,079,786 bytes exceeded the limit |
| Same Collector command with `-count=2` after fix | 0 | 29,701 bytes on both runs; source observation changes while raw and hosted-image fields survive |
| `docker compose exec backend-tools go test ./internal/domain/repository -run TestAdminCardDisplayDoesNotLoadSourceHTML -count=2 -v` | 1 before fix, 0 after | 21,612 bytes before, 1,106 after; scope, display fields and missing-row behavior checked |
| `docker compose exec backend-tools go test ./internal/domain/repository ./internal/domain/service ./internal/adapters/ingestion/pokemonasia ./internal/adapters/ingestion/tcgcollector ./internal/domain/catalogidentity -count=1` | 0 | Affected packages pass; `catalogidentity` has no standalone test files, and ingestion tests exercise its rules |
| `scripts/verification/backend.sh test` | 0 | Full `go test -race ./...` suite passes, including HTTP routes, ingestion, repositories, services and source-policy tests |
| `scripts/verification/backend.sh build` | 0 | Final backend build passes |
| `scripts/verification/backend.sh format` | 0 | Final source passes gofmt |
| `scripts/verification/backend.sh vet` | 0 | Final source passes go vet |
| `scripts/verification/backend.sh lint` | 0 | Final source passes golangci-lint |
| `git diff --check` | 0 | No whitespace errors |

An earlier full race-suite invocation exceeded the tool's 120-second wait. Its container process ended without a captured final result. The final invocation used a 600-second limit and exited 0; no failure from the earlier run was accepted as a baseline.

Logs use `/tmp/cardstack-10-*`, including `final-all-tests.log`, `final-focused.log`, `final-format.log`, `final-vet.log`, `final-lint.log` and `admin-red.log`. No YAML changed, so YAML validation does not apply. No debug logs or throwaway source harnesses remain. The byte counters stay in `_test.go` files; no test-only production hooks were added.

## Delivery state

The changes now use `fix/reduce-database-transfer`, based on `origin/main` at `52633668`. This branch includes only the five commits that were local to the old branch, plus these findings and the completed issue. It excludes the remote `fix/catalog-worker-dokploy` commits. The ingestion fix is `135ed636`, the binder fix is `7da6712c`, and the Admin fix is `96903930`. Their original commits passed the normal pre-commit checks. After the branch split, `git range-diff` confirmed that all five copied patches match their originals. The affected ingestion, repository and service packages passed again. The full race suite was not rerun after the split. No push or PR was requested.

The independent preservation review found no actionable defects. It checked every identity input, transaction reuse, full-row writes, display-only callers and byte counters. It reran the affected ingestion/repository/service packages and connected Admin, binder and held-image route tests; all commands exited 0. Its measured bytes were Asia 29,686, Collector 29,701, binder 8,111 and Admin 1,106. The binder value uses the richer retained regression fixture, not the app-flow sweep. The review did not rerun pre-fix controls or the full race suite; the parent ran those checks. No source changed after that review.
