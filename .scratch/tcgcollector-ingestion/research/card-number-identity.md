# Does TCG Collector require numeric card numbers?

**No.** Saved TCG Collector pages in production show nonnumeric Mew numbers and numeric numbers for the disputed energies and promo. The numeric values come from Collector’s displayed card-number fields, not an importer-generated sequence. Collector’s reason for using those values remains unknown.

Checked on 2026-12-03. Goal: explain the numbering mismatch for catalog maintainers. This note uses saved source HTML, importer code and the physical-card checks reported in this session.

## Evidence from saved source pages

A read-only query through the `Cardstack` DBX connection inspected `cards.raw`. These are persisted source-page snapshots, not current live-page checks. The importer saves the page’s main HTML through `parseCardPage` and `rawMain` (`backend/internal/adapters/ingestion/tcgcollector/cards.go:205-255`).

The query extracted the text beneath the `Card number` heading for all 20 selected records:

| Set and cards | Catalog `local_id` | Saved Collector `Card number` |
| --- | --- | --- |
| MA6, three Mew | `R/RGB`, `G/RGB`, `B/RGB` | `R/RGB`, `G/RGB`, `B/RGB` |
| S10b, eight basic energies | `094` through `101` | `No. 094` through `No. 101` |
| S8a, eight basic energies | `031` through `038` | `No. 031` through `No. 038` |
| S-P, Champions Festival | `389` | `No. 389` |

Representative production records make these source excerpts traceable:

- MA6 Mew `R/RGB`: `01a15974-13f5-7b59-b2ee-4802fdca1491`
- S10b Darkness Energy `100`: `01a158f4-a66e-7b87-965c-1bfb721e5192`
- S8a Darkness Energy `037`: `01a158f4-f58d-735d-9189-1615d9d6f797`
- S-P Champions Festival `389`: `01a158f6-2964-7a0e-b185-47e86aaa93bb`

This read-only query retrieves the relevant fields without exposing full page bodies:

```sql
SELECT s.code, c.id, c.local_id, c.name,
       btrim(substring(c.raw FROM
         'Card number</div>[^<]*<div[^>]*>[^<]*<span[^>]*>([^<]*)'
       )) AS captured_collector_number
FROM cards c
JOIN expansion_sets s ON s.id = c.expansion_set_id
WHERE c.created_by = 'tcgcollector'
  AND ((s.code = 'S10b' AND c.local_id IN
          ('094','095','096','097','098','099','100','101'))
    OR (s.code = 'S8a' AND c.local_id IN
          ('031','032','033','034','035','036','037','038'))
    OR (s.code = 'S-P' AND c.local_id = '389')
    OR (s.code = 'MA6' AND c.local_id IN
          ('R/RGB','G/RGB','B/RGB')))
ORDER BY s.code, c.local_id;
```

Result: 20 rows, each with a nonempty captured number. Only SELECT queries ran; no production records changed.

## What the importer changes

The listing parser reads `div.card-image-grid-item-info-overlay-number` into `Number`. It reads the separate `data-card-id` into `TCGCollectorID` and keeps the page URL separately (`backend/internal/adapters/ingestion/tcgcollector/cards.go:119-143`). A website resource ID is not the catalog card number.

`cardNumber` extracts digits before `/`. `textCardID` preserves a nonnumeric number such as `R/RGB` (`backend/internal/adapters/ingestion/tcgcollector/cards.go:156-176`). `collectorLocalID` matches existing numeric values or exact text, then pads new numeric values to the set’s width (`backend/internal/adapters/ingestion/tcgcollector/source_policy.go:63-100`). It does not assign the next available card number.

The saved detail pages independently show the same disputed numeric values as the catalog rows. This rules out an importer-generated sequence as their explanation. The snapshots do not prove why Collector chose them.

## Physical-card evidence and matching limits

The operator checked S10b’s physical cards: their printed numbers use type codes such as `DAR`. The operator confirmed that Collector’s `094` through `101` rows duplicate those basic energies. The operator also checked Champions Festival: the physical card prints `S-P`, while Collector displays `No. 389`.

The operator also verified S8a’s physical cards and confirmed the same mismatch: Collector’s `031` through `038` rows duplicate Asia’s type-coded basic energies. All 16 basic-energy pairs across S10b and S8a now have operator confirmation. The agent did not compare images; this confirmation comes from the operator’s checks, not name-only matching.

Collector’s support for `R/RGB` disproves a universal numeric-only restriction. It does not establish whether a narrower rule applies to energy codes or unnumbered promos. Source-specific catalog numbers and printed card numbers must remain distinct concepts; do not automatically merge records by name.

## Unresolved policy and access limits

The worker found no accessible first-party explanation for Collector’s numbering choices. Direct fetches of the site returned HTTP 403, and the configured Exa search provider returned HTTP 429. The worker also attempted a Mew URL copied from a crafted test fixture; that attempt does not establish a real live-page address.

The crafted Mew list fixture tests parsing only; it is not first-party evidence. The production source-page excerpts above replace that fixture as evidence for nonnumeric support and the disputed number fields. No challenge bypass, code change, ingestion or live Restart ran.
