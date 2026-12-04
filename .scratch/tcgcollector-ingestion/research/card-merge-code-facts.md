# What existing code must a Card merge preserve?

Checked on 2026-12-03 at base `c796b846`. This note records code facts and read-only production schema checks, not an implementation plan or approval to change data.

## Persisted references and uniqueness

A production `pg_constraint` query confirms seven tables with foreign keys to `cards`. A `pg_indexes` query confirms the relevant uniqueness rules:

| Reference | Merge concern |
| --- | --- |
| `inventory_entries.card_id`, `wishlist_items.card_id` | Unique per Collection/Card and profile/Card respectively; duplicate quantities need an explicit combine rule |
| `trade_items.card_id` | Unique by Trade, side, Card and source Collection; preserve accepted offer meaning when rows combine |
| `binder_slots.card_id`, `scan_feedback.card_id` | Preserve every Slot and feedback reference |
| `card_embeddings.card_id`, `embedding_batch_cards.card_id` | Unique by Card/model/source and batch/Card respectively; preserve image validity and pending provider-job tracking |

Production also has a unique index on `cards(expansion_set_id, local_id)`. It cannot represent distinct Champion, Finalist and Top 4 designs with one shared printed number. The accepted design separates Card identity from that number; changing only ingestion would not remove this schema constraint.

The explorer initially listed `card_variants` from a historical migration. Production has no such Card foreign key, and `20260923000000_rework_catalog_schema.sql:12` drops that table. Do not infer a current finish model from the original catalog migration.

## Upstream record identifiers

Collector’s temporary `cardListing` contains `TCGCollectorID`, `Number`, `PageURL` and `ImageURL` (`backend/internal/adapters/ingestion/tcgcollector/cards.go:63-70`). `cardFromPage` does not store the record ID or page URL on Card (`cards.go:566-594`). Asia’s mapper stores the number, source-image URL and raw page, not an explicit source-record ID or page URL (`backend/internal/adapters/ingestion/pokemonasia/mapper.go:248-280`).

The Card entity has no dedicated upstream record-ID or source-page-URL field (`backend/internal/domain/entity/card.go:28-60`). Do not assume every ID can be recovered from raw HTML. Collector’s saved raw pages do establish its displayed number fields; see [the numbering evidence](card-number-identity.md).

## Existing image computations and order

`FetchCardImage` hashes fetched bytes with SHA-256 and uses that hash as an image version (`backend/internal/adapters/ingestion/pokemonasia/images.go:191-206`). This detects exact byte equality, not visual similarity. Different encoding or crop can change that hash without changing the printed Card.

The reprint reporting command compares stored vectors after grouping by normalized name across published sets (`backend/cmd/tune-scan/reprints.go:28-128`). `NearestCards` also searches stored vectors (`backend/internal/domain/repository/embedding_repository.go:231-272`). These queries do not generate new embeddings and do not provide a ready-made same-set source-record review flow.

`GeminiImageEmbedder.Embed` calls the configured Gemini model with image bytes (`backend/internal/adapters/embedding/gemini.go:66-89`). New calls can incur provider charges; comparing existing valid vectors does not require a new model call. No local visual-similarity implementation was found in the inspected ingestion, image and reprint modules; this is a scoped finding, not an exhaustive repository claim.

Asia ingestion obtains the source-image URL before saving the Card, then attempts image hosting (`backend/internal/adapters/ingestion/pokemonasia/ingest.go:468-500`). The runner orders ingestion before hosting and embedding submission (`backend/internal/adapters/job/catalogrunner/operations.go:25-104`). A new source image therefore does not necessarily have a stored vector when identity matching needs it.

## Limits

Only schema metadata queries ran for these checks. No private holdings were read, no data changed, and no provider jobs ran. The explorer did not inspect every ingestion adapter or all Admin UI code. These facts do not select an algorithm, similarity threshold or database migration.
