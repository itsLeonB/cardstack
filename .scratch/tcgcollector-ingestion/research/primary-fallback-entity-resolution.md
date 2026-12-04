# How do catalogs resolve an entity when sources publish it under different IDs?

This note compares documented identity and merge mechanisms with recommendations for Cardstack; it does not choose a catalog policy. Established systems preserve source identifiers separately from canonical identity, make uncertain matches reviewable, and retain redirects or links when records merge. For this catalog, a name-only or probabilistic match is not safe evidence of identity.

## Findings from first-party sources

### OpenRefine: reconcile candidates, retain the chosen entity link

[OpenRefine’s reconciliation guide](https://docs.openrefine.org/manual/reconciling) describes semi-automated matching against external sources. Its overview states that human judgment is needed to review and approve results. When a result is unclear, it shows candidates with scores for a person to choose; a matched cell keeps both the original value and the external entity link. Scores vary by service, so they are not a universal confidence scale.

OpenRefine also supports reconciliation by known unique identifiers, but warns that this assumes the IDs already exist and does not check them. The guide notes that IDs that no longer exist can produce false positives. This is a useful distinction: a known source ID can establish a link only when the source mapping is valid; a candidate score is not an identity decision by itself.

### Wikidata: merge only after confirming identity, redirect the retired ID

[Wikidata’s merge guidance](https://www.wikidata.org/wiki/Help:Merge) says to be certain the subjects are the same. A merge pools the records’ data, then redirects obsolete item IDs. It warns that item IDs are designated for one subject and should not be reassigned after a merge. The guide also describes moving statements with references, labels, descriptions, aliases, and sitelinks, and says to resolve conflicts rather than silently discard the differences.

This is a mature example of keeping references resolvable after consolidation. The merge operation is an explicit action, not an automatic consequence of similar names. The help page is a community-maintained guide and labels itself a proposed policy or guideline; treat it as documented Wikidata practice, not a general standard.

### Reltio and Informatica documentation access

The attempted [Reltio crosswalk and survivorship pages](https://docs.reltio.com/en/articles/8292722-crosswalks) returned an unsupported-browser page, and the second Reltio documentation fetch had the same result. The attempted [Informatica Identity Resolution guide](https://docs.informatica.com/master-data-management/multidomain-mdm/10-5/configuration-guide/identity-resolution.html) returned HTTP 403. These access failures do not show that the products lack source mappings or survivorship rules. This note does not rely on either vendor for factual claims.

## Application to primary and fallback sources

The observed general case has two records for one real entity: the fallback source creates a Card first, then the primary source publishes the same Card under a different source ID. A robust identity model separates the Card’s stable internal identity from each source’s identity. A mapping then records which source record IDs refer to that Card. The mapping can also preserve the source URL or source key, the evidence and decision that established the link, and when it was checked.

An idempotent ingestion rerun should resolve the source ID through that mapping before attempting insertion. If the primary record arrives after a fallback record, the importer should attach the new primary ID to the existing Card when identity is established, not make another Card. If no mapping exists, exact deterministic evidence can establish an automatic match; ambiguous candidates should stop for review, not trigger a name-only merge. A review decision should be retained so the next run uses it consistently.

A source mapping does not define field ownership. Field values need provenance and an explicit survivorship rule. Cardstack’s existing [Source glossary](../../../GLOSSARY.md) says Asia replaces safely matched Collector metadata, existing Asia and Admin metadata stays unchanged, and the last metadata updater is recorded. [ADR-0021](../../../docs/adr/0021-catalog-rows-record-who-created-and-last-updated-them.md) describes the approved write rules and locked writes. Any identity change must preserve these protections: an identity match may link source IDs without granting that source permission to overwrite protected fields.

A useful field model distinguishes at least these states:

- **Present value**: the source supplied a value; apply the field’s authority and protection rule.
- **Missing value**: the source did not provide the field; normally preserve the current value rather than treating absence as deletion.
- **Unavailable source**: the fetch failed or the source could not be checked; make no claim about the entity or field.
- **Explicit clear or deletion**: the source intentionally removed a value or entity; apply only if the source contract and catalog policy define this signal and its authority.

The source documentation reviewed here does not define how Cardstack should interpret missing fields, explicit clears, or source deletions. This requires a product decision; a failed fetch must not act as a clear.

## Duplicate rows, references, and write safety

If both source records already created Cards, a confirmed merge must choose one stable Card ID as canonical, preserve all references to it, and retain a resolvable mapping or redirect from every retired ID. Wikidata demonstrates redirects after merges; OpenRefine demonstrates retaining a source entity link alongside the original cell value. Cardstack should also inventory every foreign-key/reference path before any consolidation. Inventory Entries and other references must not become orphaned, lose meaning, or silently change the Card a person owns.

The merge must not combine Reprints across Expansion Sets, distinct art or printings, or imply Card Variant tracking. Those are separate catalog entities or unmodeled distinctions under the glossary. Identity evidence must establish the same Card within its Expansion Set, rather than merely a similar name or image.

Concurrent ingestion and Admin edits can invalidate a match or overwrite a protected value between fetch and write. The write should re-check identity and field ownership while holding the same row-level lock or transaction used for the update. A uniqueness constraint on the source-to-Card mapping can prevent two concurrent runs from attaching the same source record to different Cards; conflicting attachment attempts should fail into explicit review rather than choose a winner silently. These are recommendations, not claims about OpenRefine or Wikidata internals.

## Smaller alias design or full source-record model

An explicit alias design is the smallest adequate step when the number of exceptional identities is small and operators can verify each mapping. It can store a normalized source/set/card alias that points to the stable Card, with uniqueness and conflict checks. It must distinguish a true alias from a normalization rule: a general alias such as a shared promo code can be ambiguous, and one source key may not uniquely identify a Card. Exact, operator-confirmed mappings are safer than broad fuzzy rules.

A source-record-to-canonical-entity model is justified when sources routinely assign different IDs, one source record can represent multiple catalog entities, source IDs change, mappings need audit history or review state, or many sources and fields need independent provenance and survivorship. It gives a clear place for source IDs, match evidence, decisions, and historical mappings, but adds schema and operational cost. The trigger should be observed repeated need, not a desire to build a generic MDM system in advance.

For the reported Asia and Collector case, explicit per-entity aliases may be adequate if the verified exceptions remain bounded and each key is unique. Existing set-code-plus-local-number matching cannot resolve verified cross-number identities by itself. A future ingestion rule must also run on Restart; otherwise a later full Asia ingestion can recreate duplicates even if a one-time repair consolidates today’s rows. No conclusion here selects a schema or chooses which existing Card ID to keep.

## Decisions for a later operator interview

1. Which source identifiers need durable mappings: source URL, internal source ID, printed number, set plus number, or more than one?
2. Who can approve a non-exact identity match, and what evidence is enough for automatic linking?
3. When two existing Cards are confirmed duplicates, which internal ID survives, and which references or histories must remain visible?
4. Which fields can each source fill, replace, clear, or delete, and how do Admin edits change those rules?
5. Should a source-record model wait until confirmed cases outgrow a small explicit alias list?

## Sources and checks

Access date: 2026-12-03. Parent checks independently fetched the OpenRefine and Wikidata guides and confirmed the cited matching, retained-link and redirect passages. Application rules above remain recommendations, not documented implementations of primary/fallback ingestion.

- [OpenRefine, Reconciling](https://docs.openrefine.org/manual/reconciling), sections “Overview,” “Reconciling with unique identifiers,” and “Fetching more data.” The guide says reconciliation is semi-automated and human judgment approves unclear matches; it retains original cell values with matched entity links and warns that nonexistent IDs can create false positives.
- [Wikidata, Help:Merge](https://www.wikidata.org/wiki/Help:Merge), sections “In a nutshell,” “Automatic merge,” and “Unmerging.” The page describes pooling data, redirecting obsolete IDs, moving referenced statements and resolving conflicts; it identifies itself as a proposed community guideline.
- [Reltio, Crosswalks](https://docs.reltio.com/en/articles/8292722-crosswalks) fetch result: unsupported-browser page; not used as evidence.
- [Informatica, Identity Resolution](https://docs.informatica.com/master-data-management/multidomain-mdm/10-5/configuration-guide/identity-resolution.html) fetch result: HTTP 403; not used as evidence.
- Web search attempts for Reltio and Informatica primary documentation failed with Exa HTTP 429. No access protection was bypassed.
- Repository context read: `AGENTS.md`, `docs/agents/conventions/serena.md`, `GLOSSARY.md`, `docs/adr/0021-catalog-rows-record-who-created-and-last-updated-them.md`, and `.scratch/tcgcollector-ingestion/research/card-number-identity.md`.
