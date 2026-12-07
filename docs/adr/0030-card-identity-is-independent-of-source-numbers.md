# Card identity is independent of source numbers

Accepted design; implementation pending. One Card keeps its stable internal identity and links to each platform’s source record, even when their card numbers differ. Each ingested Card records its source links; this replaces number-only cross-source identity matching in [ADR-0021](0021-catalog-rows-record-who-created-and-last-updated-them.md), not its metadata or Admin protections.

Verified S10b and S8a basic energies use printed type codes in Pokémon Asia and numeric identifiers in TCG Collector. Number normalization cannot establish those matches, and one-time cleanup would not prevent repeat imports. We chose stored source-record links over exception-only aliases so ingestion can reuse confirmed matches on every run.

Unique, equivalent set-code and card-number matches remain automatic unless the source reuses that Card number. Reused numbers such as the promo number M-P require review even when the displayed numbers match; each source record keeps its own identity. An Admin must also confirm a new cross-source number mismatch before its source records share a Card; names and images can suggest candidates but do not prove identity.

Suspect source records wait for review instead of creating temporary duplicate Cards. Pending reviews do not fail the catalog run or block unrelated ingestion and asset work; existing confirmed Cards remain usable. Both confirmed matches and confirmed non-matches persist so reruns do not repeat resolved reviews; an Admin can reopen a decision when its evidence changes.

When duplicate Cards already exist, prefer an Asia-created Card as the survivor; if that preference does not determine one Card, an Admin selects the survivor. Move stored references to the survivor; never reuse a retired ID for a different Card. When only a Collector-created Card exists and Asia later supplies its matching source record, link that record to the existing Card without creating an Asia duplicate.

Champion, Finalist and Top 4 Simbol Kemenangan prints remain distinct Cards despite sharing a name and printed number. Finish-only differences remain outside the current model.

Merge duplicate Inventory Entries by adding quantities, preserve every binder Slot, and derive binder quantities from Slots. Add duplicate wishlist requests rather than discard recorded demand. An active locked Trade does not postpone a confirmed identity-only merge: its Card references follow the survivor while its accepted printed Cards, quantities, source Collections and acceptances remain unchanged.

Review likely duplicates rather than every unmatched record. Similar images within the same Expansion Set or reused Card numbers can trigger review; names only support other evidence and do not trigger review alone. A new record with no likely match can create a Card automatically; this accepts a risk of missed duplicate candidates. If required images cannot be fetched, hold that record for retry or review instead of treating unavailable evidence as no match. Stored source links prevent known source records from creating duplicates on reruns, but they do not prove identity for unseen records.

The approved issue 12 exclusion in the [catalog spec’s Implementation Decisions](../../.scratch/catalog-ingestion-and-merging/spec.md#implementation-decisions) supersedes this ADR’s former retired-ID redirect promise. This scope excludes a retired-ID alias table or lookup.

New public Card links use stable internal Card IDs. Retire old set-and-number links rather than maintain bookmark compatibility. Distinct printed designs can therefore have separate links even when their printed numbers match.

A linked source record moving to another Expansion Set or changing to a non-equivalent Card number requires review before changing the Card. Keep the existing Card usable while holding the suspect source update; equivalent number formatting changes do not require review.

Existing Admin protections still apply. When both duplicate Cards have conflicting Admin edits, prefer the Asia-created Card’s edits; if no unique Asia-created survivor exists, keep the Admin-selected survivor’s edits. Retain the retired record’s values as review evidence. For unprotected Collector metadata, a later confirmed Asia link changes the displayed number to Asia’s printed number while preserving the internal Card ID; the Collector source record retains its own number.

Keep merge evidence and before/after values for manual repair; automatic unmerge stays out of scope. This history does not grant Admins access to private holdings beyond their existing permissions. Delay only the affected merge while either Card has an active embedding job, retaining that provider job rather than discarding or resubmitting paid work.

Use local visual comparison for incoming images and reuse valid stored embeddings when both compared images already have them. Do not add Gemini calls for duplicate detection; normal catalog embedding work remains separate. Validate the local comparison against confirmed duplicate pairs and distinct printed designs before enabling automatic creation based on its results.
