# Normal-app database transfer findings

## Scope and method

- Base: `87980e73177eb50294c0307196279ad86d6ce692`; commit: `87be48494b1cf8c3e732775e8c19a7c94d0a73cc`; worktree: `/home/leon/.t3/worktrees/cardstack/t3-9a66a959-5d36ff4be892cb46`.
- Measured actual PostgreSQL-to-client bytes at the repository boundary, not HTTP responses, browser requests, production usage or monthly Neon totals.
- Used the worktree's existing Compose PostgreSQL 18/pgvector service and the backend tooling container. No scraping, paid calls, production writes or catalog restart.
- A pgx `DialFunc` wraps `net.Conn.Read` with an atomic byte counter. A single connection uses simple protocol. Setup, migrations, transaction start, warm-up and rollback sit outside measurement windows. The local connection has TLS disabled; counts include PostgreSQL protocol framing and results, not estimated row sizes.
- The flow fixture has one published Expansion Set, 100 Cards with 20,480 bytes of raw HTML each, hosted image keys, nine occupied binder Slots and matching Inventory Entries, plus 30 Wishlist Items. Lists return 24 rows; collection and binder queries return nine; candidate hydration returns five. A transaction rolls the fixture back.
- Query counts below count actual executed SELECTs. GORM's dry-run visibility subquery callback is not a separate database read. The first callback capture reported five for binders; excluding `tx.DryRun` showed four. Admin edit also executes one UPDATE, not included in its SELECT count.

## Measured flows

All bytes are measured, not estimates. Before and after use the same fixture program and row counts. Fresh UUIDs and timestamp text can change totals by a few bytes.

| Flow / repository query | Rows returned | SELECTs | Before bytes | After bytes | Classification |
| --- | ---: | ---: | ---: | ---: | --- |
| Catalog browse, `CatalogRepository.SearchCards` | 24 | 2 | 10,461 | 10,461 | Justified access: count plus summary columns; no raw HTML |
| Catalog name search, second page | 24 | 2 | 10,461 | 10,461 | Justified access: count plus summary columns; page starts at local ID 025 |
| Card summary lookup, set ID + local ID | 1 | 2 | 1,005 | 1,005 | Justified access at this query boundary; separate browser/detail request sequences unverified |
| Collection entries, including a physical deck stored as a Collection | 9 | 2 | 4,365 | 4,365 | Justified access: count, summary and owned quantity |
| Master Inventory | 9 | 2 | 4,365 | 4,365 | Justified access: count, summaries and aggregate quantities |
| Binder page, `BinderSlotRepository.ListSlotsOnPage` | 9 Slots + 9 Cards + 1 rarity + 1 set | 4 | 192,001 | 7,619 | Confirmed waste, fixed: Card preload returned unused raw HTML |
| Wishlist list | 24 | 2 | 10,915 | 10,915 | Justified access: count, summaries, wanted/owned quantities |
| Scan candidate hydration, `MatchRepository.CardsByIDs` | 5 | 1 | 2,586 | 2,586 | Justified access: one batch summary read; full matching/photo/model flow unverified |
| Admin browse, `IncludeUnpublished: true` | 24 | 2 | 10,461 | 10,461 | Justified access: summary columns |
| Admin detail lookup's base `FindFirst`, set ID + local ID | 1 | 1 | 21,557 | 21,557 | Confirmed waste, left for parent: response mapper ignores Raw |
| Admin edit's locked read + base Update | 1 | 1 + 1 UPDATE | 21,583 | 21,583 | Justified full-row read for the existing read-modify-write path; preserve raw/source/image fields |
| Separate named playing Deck flow | — | — | — | — | Unverified: no separate Deck repository/service/entity exists in this checkout; do not confuse this with a Collection's informal deck label |

## Cause and preservation

`ListSlotsOnPage` used `Preload("Card")`. The only production caller is `binderPageService.Page`'s page-read path, which maps Cards through `mapper.ToBinderCardSummary`. That mapper uses Card identity, name, category, tags, illustrator, image key and preloaded Rarity/Expansion Set. It never uses `Card.Raw`.

The fix adds a preload callback with `Omit("Raw")`. It keeps every other Card column and both relations; it does not introduce an arbitrary field list, change visibility predicates, change owner checks, change ordering/pagination or touch writes. Nine raw values account for 184,320 bytes; the measured reduction is 184,382 bytes including removed column framing, about 96%. Four batched reads remain, with no per-Slot Card read. No repeated-read defect was confirmed in the measured repository calls. Cross-request repetition remains unverified.

The retained regression uses 100 Cards with 20 KB raw each and nine occupied Slots; 91 unrelated Cards also carry raw. It counts actual database bytes, requires less than 20,000, asserts empty returned Raw, and checks identity, local ID, name, category, tags, illustrator, image key and preloaded rarity/set fields. It rolls back all fixtures. With the production fix temporarily removed, `git diff -- binder_slot_repository.go` was empty and the final regression failed at 192,483 bytes; restoring the fix passed at 8,109 bytes. The broader repository run passed at 8,105 bytes. This retained fixture adds richer summary values than the flow-measurement fixture, hence its slightly larger totals.

## Exact Admin finding for parent

`cardAdminService.GetCard` in `backend/internal/domain/service/card_admin_service.go` calls the generic Card repository's `FindFirst` with `Model: entity.Card{ExpansionSetID: req.ExpansionSetID, LocalID: req.LocalID}`. The generated query selects every Card column and returns one row. It received 21,557 bytes when that row held 20,480 raw bytes. `mapper.ToAdminCard` returns ID, expansion-set ID, local ID, name, category, tags, rarity ID, illustrator and an image URL derived from ImageKey; it ignores Raw. This is a repository-boundary measurement of the actual service query shape, not a measurement of the Admin HTTP endpoint.

Smallest safe query seam: add a display-only `FindForDisplay(ctx, expansionSetID, localID) (entity.Card, error)` to CardRepository; use transaction-aware `GetGormInstance`, `Omit("Raw")`, both equality predicates and the existing zero-result semantics. Call it only from `GetCard`; retain the service's nil/empty identity guards and not-found mapping. Leave generic `FindFirst` and all locked write/image/source reads unchanged. Add the interface mock entry and a populated query-boundary byte test. `crud.Specification` has no projection option, so avoid changing the shared generic implementation. Parent confirmed that this work stays outside this child's scope.

## Checks and receipts

| Command | Exit | Result |
| --- | ---: | --- |
| `docker compose exec db psql -U cardstack -d cardstack -tAc "select 1 from pg_available_extensions where name = 'vector'"` | 0 | Printed 1 |
| `docker compose exec backend-tools go test ./internal/domain/repository -run 'TestUserFacingCardQueriesDoNotSelectRaw\|TestBinderSlotRepository_ListSlotsOnPage' -count=1 -v` | 0 | Initial existing tests; did not prove populated preloads |
| `docker compose exec backend-tools go test ./internal/domain/repository -run '^TestBinderPageDoesNotLoadSourceHTML$' -count=1 -v` | 1, then 0 | Intended red: raw HTML and byte budget; green after fix |
| `docker compose exec backend-tools go test ./internal/domain/repository -run '^TestAppCardTransfer$' -count=1 -v` | 1, then 0 | Temporary multi-flow measurement harness; binder budget alone failed before fix. Harness removed after measurement to keep only the owning regression |
| `docker compose exec backend-tools go test ./internal/domain/repository -run 'TestBinder\|TestUserFacingCardQueriesDoNotSelectRaw\|TestRawColumnCheck\|TestCatalogRepository\|TestWishlistRepository\|TestMatchRepository\|TestCollectionRepository\|TestInventoryRepository' -count=1 -v` | 0 | Affected repository flows passed |
| `docker compose exec backend-tools go test ./internal/domain/repository -count=1 -v` | 0 | Full repository package passed, 4.260 s |
| `docker compose exec backend-tools go test ./internal/domain/service -run 'TestBinder\|TestCardAdmin\|TestCatalog\|TestWishlist\|TestInventory\|TestSharedCollection' -count=1 -v` | 0 | Affected services passed, 0.102 s |
| `docker compose exec backend-tools go test ./internal/adapters/http/routes -run 'TestBinder' -count=1 -v` | 0 | Binder routes passed, including page Cards/Unidentified display, ownership, transaction participation and write refusals, 7.390 s; no endpoint byte claim |
| `scripts/verification/backend.sh format` | 0 | gofmt clean |
| `scripts/verification/backend.sh vet` | 0 | go vet passed |
| `scripts/verification/backend.sh lint` | 0 | 0 issues |
| `git diff --check` | 0 | Clean |
| `git commit -m "fix(backend): omit raw HTML from binder page reads"` | 0 | Commit `87be48494b1cf8c3e732775e8c19a7c94d0a73cc`; normal pre-commit format/vet/lint passed again |

Logs: `/tmp/app-transfer-before.log`, `/tmp/app-transfer-after.log`, `/tmp/app-transfer-final-red.log`, `/tmp/app-transfer-tests.log`, `/tmp/app-transfer-repository-all.log`, `/tmp/app-transfer-services.log`, `/tmp/app-transfer-routes.log`, `/tmp/app-transfer-format.log`, `/tmp/app-transfer-vet.log`, `/tmp/app-transfer-lint.log`.

No unresolved test failure accepted. Only intended pre-fix regression failures occurred. No YAML changes, so YAML validation does not apply. Serena's active path matched this worktree; no fallback was needed. No subagents, PR or push.

## Remaining

Parent owns ingestion identity/source-precedence checks and the confirmed Admin detail read fix. Browser/full-stack transfer, full scan inference and separate Deck behavior remain unverified. This note stays uncommitted; only the binder query and its regression belong in the child commit.
