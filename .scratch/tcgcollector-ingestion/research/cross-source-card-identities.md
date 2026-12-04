# How catalogs separate card identity from printed numbers

This note compares Scryfall and MTGJSON data models with the verified Asia and TCG Collector mismatch. It records documented data shapes, not undocumented merge algorithms; it does not choose a Cardstack identity policy.

## Evidence from published catalogs

| System | Identity fields and scope | External IDs and print details |
| --- | --- | --- |
| Scryfall | `id` is unique for a Scryfall card object, which represents a printing; `oracle_id` is shared across reprinted editions and separates same-name game objects. | One object also carries `set`, `collector_number`, `lang`, `finishes`, promo and variation fields, plus marketplace IDs such as `tcgplayer_id`. |
| MTGJSON | `uuid` is MTGJSON's unique identifier for a Card (Set) record, which is nested under a Set; the model does not define it as a cross-set card identity. | Each Card (Set) has `setCode`, string `number`, `language`, `finishes`, `identifiers`, and `skuIds`; its identifiers map to named source systems. |

Scryfall's [Card Objects reference](https://scryfall.com/docs/api/card-objects) says `id` uniquely identifies a card in its database, while `oracle_id` stays consistent across reprinted editions and remains unique among same-name objects. The same reference says `collector_number` is a string that can include letters or symbols, `lang` identifies the printing language, and `finishes` can include foil, nonfoil, and etched. It separately defines `illustration_id` as an art identifier consistent across reprints. These are different scopes: object/printing, oracle identity, artwork, and finish availability.

Scryfall's live [Black Lotus print search](https://api.scryfall.com/cards/search?order=released&q=oracleid%3A5089ec1a-f881-4d55-af14-5d996171203b&unique=prints) returns multiple print objects with the same `oracle_id` and different `id`, set codes, collector numbers, release dates, and finish fields. For example, the fetched Alpha (`lea`, number `232`) and Vintage Masters (`vma`, number `4`) records have distinct Scryfall IDs but the same Oracle ID. This example shows how Scryfall groups gameplay identity while preserving individual print records; it does not establish that Cardstack's Card should use either scope.

The [Scryfall Card Objects reference](https://scryfall.com/docs/api/card-objects) also lists `multiverse_ids`, `mtgo_id`, `tcgplayer_id`, and `cardmarket_id` as external system identifiers. They are not substitutes for Scryfall's own `id` or `oracle_id`; the reference notes that some identifiers can be absent. A Scryfall identifier therefore cannot be assumed available for every print or treated as a universal cross-provider key.

MTGJSON's [Card (Set) model](https://mtgjson.com/data-models/card/card-set/) defines a card as one record in a set and includes `uuid`, `setCode`, `number`, `language`, `finishes`, and `identifiers`. The [Identifiers model](https://mtgjson.com/data-models/identifiers/) makes external IDs explicit, including `scryfallId`, `scryfallOracleId`, `tcgplayerProductId`, and retailer IDs. Its text distinguishes Scryfall's print identifier from its Oracle identifier and says the latter is consistent across reprinted editions.

MTGJSON also separates finishes from the set-card record. Its [SKU IDs model](https://mtgjson.com/data-models/sku-ids/) describes UUIDs for each finish variant of a card printing at a specific language, with separate `foil`, `nonfoil`, `etched`, `signed`, and `other` entries. The Card (Set) model says finishes are not mutually exclusive. This shows one system can represent one printing with several available finishes and optional finish-level product IDs without turning every finish into a separate base card record.

These sources document the identifiers and their stated scopes. They do not document the complete algorithm that either project uses to decide whether two newly imported records are the same card, nor do they prove how a source prevents duplicate imports.

## What prevents a repeat import

A stable source record ID can tell an importer that it has seen the same record from that source before, if the importer stores that ID and checks it on each run. The published Scryfall and MTGJSON fields show that such IDs exist, but the cited model documentation does not establish either project's importer behavior or a cross-provider duplicate check.

For Cardstack, the supplied case notes establish the current match rule as set code plus local ID, with numeric aliases normalized. That rule cannot join Collector's numeric `094`–`101`/`031`–`038` records to Asia's printed energy-code Cards, or Collector's `389` Champions Festival record to the Asia `S-P` print. A full Asia ingestion rerun can recreate those duplicate Cards unless future ingestion rules recognize the confirmed correspondence before inserting.

To avoid a duplicate on every rerun, the system needs a persisted match that ingestion consults before insert, such as a verified source-ID alias or a source-record-to-Card mapping, or a deterministic normalized key for cases where the printed key is unique. A one-time merge alone does not prevent a later re-import. When a match is verified, updating the existing Card in place preserves its stable Card ID and holdings/references; the supplied ADR-0021 context also requires preserving protected Asia/Admin metadata rules.

The verified case also limits key-based assumptions: S-P is printed on the Champions Festival card while Collector shows `389`, and different promo source pages can share printed/set code `M-P` or `SV-P`. Thus even a printed key can be ambiguous without more context, while a source-page ID identifies a source record, not necessarily a unique physical printing across sources.

## Cardstack approaches to compare

| Approach | What it solves | Limits and risk |
| --- | --- | --- |
| Explicit verified aliases | Store a reviewed mapping from a source-specific identifier or source key to the existing Card. It handles the confirmed energy pairs and Champions Festival without changing their printed identity. | Needs explicit entries and review when new mismatches appear. Reusing source IDs or set-code/number keys without source scope can create collisions. |
| Canonical Card plus source-record mapping | Keep each source's record identity and identifier in a mapping to one Cardstack Card. Reruns can resolve known source records, and several providers can map to the same Card. | Requires an explicit decision about what one Card means and how conflicts update metadata. A source mapping alone does not decide whether two different source records describe the same printing. |
| Deterministic printed-key normalization | Normalize clearly equivalent representations, such as numeric `094` and `94`, where set scope and the matching Card are unique. | Cannot infer `DAR` from `094`, or `S-P` from `389`, from syntax alone. Shared promo codes can produce multiple candidate Cards; automatic selection risks wrong merges. |

These are research options, not a recommendation. The source evidence favors keeping source identifiers, printed identifiers, and any cross-source identity relation distinct; it does not settle whether Cardstack should add a canonical identity entity or a smaller alias relation.

## Facts for the later interview

- What does Cardstack's tracked Card represent: one specific printed design within one Expansion Set, as the current glossary says, or may two provider records for the same physical print share that Card?
- Which evidence can the operator use to confirm a cross-source match: physical-card inspection, official images, matching artwork/text, or a defined combination?
- Should a verified alias identify a provider record, a provider's printed-key pair, or both, and what should happen when a provider changes its record ID or set code?
- How should the importer handle one source record that could match more than one Card, including shared promo codes: stop with a conflict, or permit an operator-selected mapping?
- Does Cardstack need to distinguish language, edition, or finish for inventory? The current glossary says Card Variant is not modeled, so the interview should not assume a finish-specific model.
- When a duplicate already has holdings or references, should the operator resolve it by updating the existing Card in place, and which source's metadata remains protected?

## Sources and limits

- [Scryfall Card Objects API reference](https://scryfall.com/docs/api/card-objects): field definitions and identity scope for Scryfall objects.
- [Scryfall Black Lotus prints API result](https://api.scryfall.com/cards/search?order=released&q=oracleid%3A5089ec1a-f881-4d55-af14-5d996171203b&unique=prints): fetched example with one Oracle ID and distinct print records.
- [MTGJSON Card (Set) model](https://mtgjson.com/data-models/card/card-set/): set-record scope and card fields.
- [MTGJSON Identifiers model](https://mtgjson.com/data-models/identifiers/): named external identifiers and their stated meanings.
- [MTGJSON SKU IDs model](https://mtgjson.com/data-models/sku-ids/): finish-specific IDs by language and printing.

Access date: 2026-12-03. The worker reported successful Scryfall and MTGJSON documentation fetches and a successful Scryfall API example. Parent checks independently confirmed the MTGJSON Card (Set) and Identifiers definitions and the Scryfall print-search API response. The parent’s Scryfall Card Objects documentation fetch returned HTTP 404, so the current page’s availability is not confirmed. Search returned HTTP 429, and several guessed paths returned HTTP 404. Retrieval failures do not prove that a source or behavior does not exist.
