# Source-aware Card ingestion and safe duplicate merging

Status: ready-for-agent

## Problem Statement

The catalog can hold two Cards for one printed design because Pokémon Asia and TCG Collector use different card numbers. The operator confirmed duplicate basic energies in S10b and S8a: Asia uses printed type codes such as DAR, while Collector uses numeric entries. At the same time, different Champion, Finalist and Top 4 Simbol Kemenangan prints share a name and printed number, so number-only or name-only cleanup can combine different Cards.

The observed run logged 54 Asia identity conflicts and failed before Collector fallback. The guard can reject an existing DAR energy because an unrelated numeric Collector-created Card shares its set, even when DAR has one exact match. Shared promo numbers also create genuine ambiguity, so the failed records must not all be force-linked.

The current workflow crawls whole sources before image work. It fetches completed Asia Cards again, does not reliably choose Collector images when an Asia image is unusable, and can stop later work after an earlier source failure. Restart repeats a saved broad step rather than selecting only the catalog work that still needs repair. A one-time duplicate cleanup would not prevent re-insertion unless both ingestion paths remember source identity.

Users need one Card for each printed design, reliable catalog images, and preserved holdings when duplicates merge. Admins need efficient repair and clear outcomes without losing Admin edits, accepted Trades or paid embedding work.

## Solution

Give each Card a stable internal identity and attach confirmed Card Source Records from both platforms. Keep source record identifiers and displayed numbers separate from the Card’s printed number. Use one Card ingestion module to select repair work, apply source priority and coordinate image readiness through the existing source adapters. Keep the existing runner responsible for scheduling and run outcomes, not duplicate source-specific business rules.

Share a paginated source-listing pass across repair and new-Card discovery. Repair existing Cards first, then add genuinely new Cards after identity checks. A Final Card has a confirmed Asia source record and a validated, hosted Asia image. Routine runs trust that proof and skip its source details and image freshness requests. A validated image awaiting hosting receives hosting-only work, not another source ingestion.

Use Collector images as fallback while keeping confirmed Asia metadata and existing Admin protections. Hold likely duplicate records for Card Match Review rather than creating temporary Cards. Persist matches and non-matches so future runs reuse the decisions. Merge confirmed duplicates through an Admin-approved operation that preserves quantities, references and evidence. Run production cleanup only after source-linked ingestion and that merge operation are safe.

## User Stories

### Card identity and source records

1. As an Admin, I want one catalog Card for one printed design, so that two platforms cannot split the same Card into duplicate entries.
2. As an Admin, I want each Card Source Record to retain its platform record ID and displayed number, so that different source numbers can refer to the same Card.
3. As an Admin, I want known source records to resolve their saved Card links on every import, so that a rerun cannot recreate an already-linked duplicate.
4. As an Admin, I want equivalent numeric numbers such as 1 and 001 to match within the same Expansion Set, so that formatting alone does not create another Card.
5. As an Admin, I want source-native text numbers such as R/RGB to remain available without numeric coercion, so that nonnumeric identity evidence is not lost.
6. As an Admin, I want a name match alone to prove neither identity nor a review candidate, so that translated and reused names cannot combine unrelated Cards.
7. As an Admin, I want Champion, Finalist and Top 4 Simbol Kemenangan prints to remain separate Cards, so that shared names and printed numbers do not erase different designs.
8. As a Collection owner, I want Reprints and Cards from different Expansion Sets or print editions to remain distinct, so that my holdings keep their original meaning.
9. As an Admin, I want metadata ownership and image source to remain separate, so that an official Card can safely use a Collector fallback image.
10. As an Admin, I want manual and durable ingestion to share identity protections, so that another ingestion entry point cannot bypass a saved match decision.

### Discovery and repair selection

11. As an Admin, I want one logical paginated listing pass per source to serve repair and discovery, so that the same listings are not scanned again for each Card.
12. As an Admin, I want listing discovery to find newly available Asia records before targeted repairs, so that Collector-only Cards can gain their confirmed primary source.
13. As an Admin, I want known Final source records to avoid repeat detail-page requests, so that completed catalog work does not consume another full crawl.
14. As an Admin, I want Final images to avoid routine source-image freshness requests, so that normal runs do not repeatedly download finished images.
15. As an Admin, I want a validated Asia image awaiting hosting to receive hosting-only work, so that an upload problem does not cause another metadata ingestion.
16. As an Admin, I want a validated Collector image awaiting hosting to avoid repeat Collector detail ingestion, so that hosting and checking for a preferred Asia source remain separate work.
17. As an Admin, I want existing Cards to receive repair before genuinely new Cards are added, so that unfinished known catalog content gets priority.
18. As an Admin, I want newly discovered records to pass through the same identity rules before Card creation, so that discovery cannot bypass deduplication.
19. As an Admin, I want unfinished source records without a Card to remain tracked, so that held or failed imports do not disappear from future work.
20. As an Admin, I want records waiting only for Admin review to avoid repeated ingestion, so that a pending human decision does not cause needless network work.

### Images and metadata priority

21. As an Admin, I want Final to require a confirmed Asia source record and a validated, hosted Asia image, so that a Collector fallback image cannot falsely complete a Card.
22. As an Admin, I want Asia metadata with a Collector image to stay non-final, so that a later usable Asia image can still replace the fallback.
23. As an Admin, I want an Asia record without a usable image to try Asia again and then Collector, so that missing official images do not prevent a safe fallback.
24. As an Admin, I want a working Collector image to remain until a preferred Asia image is hosted, so that a failed replacement does not remove a usable picture.
25. As an Admin, I want a Collector Card without a usable image to try Asia before retrying Collector, so that the preferred source gets the first repair opportunity.
26. As an Admin, I want genuinely missing images to leave work non-final for a later run, so that unfinished source content can recover without discarding the Card.
27. As an Admin, I want source images to be fetched, decoded and checked against known placeholders, so that a URL or placeholder does not count as a valid image.
28. As an Admin, I want hosting success to refer to the same validated image version, so that a Card cannot become Final from unrelated or stale hosting evidence.
29. As an Admin, I want normal runs to trust saved validation and successful-hosting evidence, so that Final Cards do not need another image request just to be skipped.
30. As an Admin, I want a confirmed Asia record to replace unprotected Collector metadata without replacing the internal Card ID, so that a primary-source arrival upgrades the existing Card in place.
31. As an Admin, I want the displayed number to use the confirmed Asia printed number when metadata is unprotected, so that a Collector number such as 100 does not remain the official display number for DAR.
32. As an Admin, I want my metadata and image edits to retain their existing protections, so that source priority does not silently overwrite my changes.

### Card Match Reviews

33. As an Admin, I want same-set image similarity or reused card numbers to identify likely duplicates, so that the review queue catches plausible cross-source mismatches.
34. As an Admin, I want new records without a likely match to create Cards automatically when evidence is sufficient, so that genuinely new fallback content does not all wait for manual review.
35. As an Admin, I want number mismatches and reused card numbers to require approval before source records share a Card, so that similarity is not mistaken for confirmed identity.
36. As an Admin, I want suspect source records to wait without creating a temporary Card, so that people cannot add holdings against an unreviewed duplicate.
37. As an Admin, I want records whose required comparison images are unavailable to wait for retry or review, so that failed image checks are not treated as proof of a new Card.
38. As an Admin, I want confirmed matches and confirmed non-matches to persist, so that reruns do not repeat the same resolved review.
39. As an Admin, I want a review decision to be reopenable when its evidence changes, so that an earlier decision can be corrected deliberately.
40. As an Admin, I want observed changes to a linked record’s set or non-equivalent number to require review, so that the source cannot silently change the meaning of an owned Card.
41. As an Admin, I want local visual comparison and valid saved embeddings to supply image clues, so that deduplication adds no Gemini calls.
42. As an Admin, I want pending reviews to remain visible without stopping unrelated catalog work, so that one uncertain identity does not delay usable Cards.

### Runs, errors and restarts

43. As an Admin, I want Start and Restart to select eligible work from saved source and image state, so that completed work survives a worker failure.
44. As an Admin, I want Restart to reuse the existing run and respect admission protections, so that retrying does not create another run or interrupt a live worker.
45. As an Admin, I want successful non-final availability checks to remain eligible on a restart, so that the system need not maintain a separate failed-only item ledger.
46. As an Admin, I want completed inserts, source takeovers and hosted images to remain after an error, so that a later failure does not discard earlier progress.
47. As an Admin, I want genuinely missing images to finish with warnings rather than fail the entire run, so that known source gaps remain repairable on a later run.
48. As an Admin, I want real source or hosting errors to leave affected work retryable while unrelated work finishes, so that partial failure does not block independent Cards or eligible later work.
49. As an Admin, I want failed fetches to mean unknown availability rather than absence, so that an outage cannot erase confirmed sources or working images.
50. As an Admin, I want run reports to distinguish missing images, pending reviews, completed work and real errors, so that I can tell which action or retry is needed.
51. As an Admin, I want existing source pacing, retry limits and access protections to remain in force, so that the new repair loop does not overload or bypass a source.
52. As an Admin, I want known embedding jobs and unknown-acceptance warnings to survive other run errors, so that Restart does not silently lose paid jobs or hide duplicate-charge risk.

### Safe Card Merges

53. As an Admin, I want a Card Merge to require confirmed same-print identity, so that cleanup cannot combine different designs merely because they look alike.
54. As an Admin, I want an Asia-created Card to be the preferred survivor, so that the existing primary-source Card remains canonical when that choice is unique.
55. As an Admin, I want an explicit survivor choice when the Asia preference does not select one Card, so that the system does not invent an oldest-ID fallback.
56. As a Collection owner, I want duplicate Inventory Entry quantities to add during a merge, so that three recorded copies and two recorded copies remain five.
57. As a binder owner, I want every Slot to keep its Card after a merge, so that binder contents and derived quantities stay intact.
58. As a wishlist owner, I want duplicate requested quantities to add during a merge, so that recorded demand is not discarded.
59. As a Trade participant, I want a confirmed identity-only merge to preserve offered Cards, total quantities and source Collections, so that canonical reference changes do not alter the deal.
60. As a Trade participant, I want locked Trade acceptances to remain valid during an identity-only merge, so that both sides do not need to accept the same offer again.
61. As an Admin, I want an Admin-edited Card to keep its protected values when merged with an unprotected duplicate, so that survivor selection cannot discard a protected edit.
62. As an Admin, I want conflicting Admin edits to prefer the Asia-created survivor or otherwise the Admin-selected survivor, so that the tie rule is predictable and retired values remain available as evidence.
63. As an Admin, I want an affected merge to wait for active embedding jobs to finish, so that cleanup does not lose paid results or resubmit them.
64. As an Admin, I want merge evidence and before/after values to remain available for manual repair, so that a mistaken merge can be investigated without promising automatic undo.

### Compatibility, privacy and rollout

65. As a catalog user, I want new Card links to use stable internal Card IDs, so that distinct Cards can have separate links despite sharing a printed number.
66. As a catalog user, I want retired internal Card IDs to resolve to their surviving Card, so that a saved ID still refers to the same printed design.
67. As an Admin, I want old set-and-number public links to be retired deliberately, so that number-based routing does not force printed numbers to remain unique.
68. As a Collection owner, I want all stored Card references to survive a merge, so that holdings, Slots, feedback and offers cannot become orphaned.
69. As an Admin, I want valid embeddings and feedback evidence to keep their correct image and Card associations, so that cleanup cannot make scanning use an unrelated or stale image.
70. As a Collection owner, I want merge and review tools not to expose my private holdings beyond existing permissions, so that catalog maintenance does not broaden Admin access to my data.
71. As a catalog user, I want existing Published and authentication rules to remain effective with ID-based lookup, so that the new links cannot expose unpublished catalog content.
72. As an Admin, I want legacy source IDs and image provenance to be established before trusting Final state, so that old metadata labels and image keys are not mistaken for proof.
73. As a maintainer, I want eligibility reads to use the needed identity and state data rather than whole source pages, so that the faster workflow does not replace network waste with large database transfers.
74. As an Admin, I want safe source-linked ingestion and a safe merge operation to precede production cleanup, so that a later workflow run cannot recreate known merged duplicates.
75. As an Admin, I want production backfill and cleanup to require a separate approved execution plan, so that a ready implementation spec does not authorize live data changes.

## Implementation Decisions

**Current scope decision:** Issue 12 is `wontfix`: no retired-ID alias table or lookup. The operator confirmed this exclusion for issue 17. This supersedes retired-ID compatibility requirements below; Card Merge must still move every stored reference safely.

### Domain and module ownership

- Follow the approved Card, Card Source Record, Card Match Review, Card Merge and Final Card definitions, with ADR-0030 and ADR-0031 as the accepted design decisions. They describe intended behavior, not already-implemented functionality.
- Put matching, repair eligibility, source preference and image readiness behind one shared Card ingestion policy. Keep source fetching and parsing in the real Asia and Collector adapters, and scheduling/checkpoint ownership in the existing runner. Preserve locality rather than add a pass-through planner or generic workflow engine.
- Preserve the source-limited intent, filters, dry-run protections and admission controls of existing manual commands. Share safe identity and image-write rules without silently granting a source-specific command new source access.
- Keep interfaces at the production entry points used by callers and tests. Add no test-only public helpers, configurable rule engine, provider plugin registry or unsupported third-source abstraction. Concrete method names and internal decomposition are implementation choices, not approved contracts in this spec.

### Identity and storage

- Persist source records using the Source and actual upstream record identifier as their unique identity. Retain the source page reference, source-native displayed number, relevant observed data, image provenance and the accepted Card link or unresolved review/retry state. Do not synthesize a source record ID from a printed number.
- A source record can be unresolved or linked to one Card. Several confirmed records, including records from the same platform when they describe the same printed design, can link to one Card. Preserve the distinction between observed source data and accepted identity when a later observation needs review.
- Do not require printed numbers to be unique within an Expansion Set. Adjust storage constraints and every number-based assumption so distinct promo designs can coexist. Scope safe number matching to the correct Game, print edition and Expansion Set; retain established set aliases and numeric equivalence.
- A unique equivalent number match can link automatically only where the number is not reused and no saved decision or conflicting evidence prohibits it. Cross-source number mismatches and reused numbers require Admin confirmation. Names and image similarity are clues, never automatic proof of a mismatched identity.
- Preserve canonical creator and metadata ownership according to the surviving Card and existing Source rules. Retain other creation/source evidence and retired values rather than rewrite history to claim that Asia created a Collector-only Card when it later gains an Asia link.

### Eligibility, discovery and readiness

- Select non-Final Cards and unfinished source records from persisted identity and image state. Include unlinked retryable records; keep review-only records waiting without repeated source ingestion. Use narrow reads for identity, readiness and comparisons rather than loading whole raw source pages into every eligibility query.
- Use one logical paginated listing pass per source per run, shared across repair and discovery. Respect existing pacing and bounded retries; a scan can involve several pages and retry attempts. Do not repeat a full scan for each eligible Card.
- Listing discovery may precede repairs to identify new Asia records. A newly observed source record is not automatically a new Card: resolve it through the same identity rules, repair existing Cards, then add genuinely new Cards when no review is required.
- Record image provenance and successful validation/hosting independently from metadata ownership. Validate fetched bytes as a decodable image and reject known placeholders. Hosted proof must correspond to the same validated image version. A nonempty URL, a legacy image key or an Asia ownership label alone is not sufficient.
- Final means a confirmed Asia record plus a validated, successfully hosted Asia image. A validated Asia image awaiting hosting is hosting-only work. Valid Collector images awaiting hosting also do not need another Collector detail ingestion; checking for a preferred Asia record is separate.

### Repair and source priority

- If an Asia record has no usable Asia image, check Asia for one, then seek a safely matched Collector fallback. Keep Asia metadata where it already has authority; image fallback does not transfer metadata ownership.
- For a Collector Card with a usable image, look for a safely matched Asia record and apply the existing takeover rules. Keep the working Collector image until the preferred Asia image is validated and hosted. For a Collector Card without a usable image, try Asia before retrying Collector.
- When an unprotected Collector-only Card gains a confirmed Asia link, retain its internal Card ID and creator provenance, apply the permitted Asia metadata takeover and use Asia’s printed number for display. Retain the Collector number on its source record. Existing Asia metadata and Admin-edited values remain protected under the approved Source policy.
- Preserve image-edit revisions, pending-upload protections and delayed-write checks. An image observation does not grant permission to replace an Admin photo. Recheck current ownership and accepted image/identity state under the write lock after network work.
- Trust saved validation and successful-hosting evidence for Final Cards during routine runs. Remove the routine refresh-all behavior for those Cards; do not add a new explicit freshness action or periodic refresh schedule in this change. Upstream changes or external object loss may remain undetected until another operation observes them.

### Review behavior and image clues

- Propose likely duplicates within the same Expansion Set using similar images or reused card numbers. Names can support other evidence but must not trigger a candidate alone. A new record with no likely candidate can create a Card automatically when the required checks completed; this deliberately accepts a risk of missed unseen duplicates.
- If required comparison images cannot be fetched, hold the record for retry or review rather than classify the failed comparison as no match. A pending review must not create a temporary Card or prevent unrelated work from progressing.
- Persist confirmed matches and confirmed non-matches, together with their supporting evidence. Permit an Admin to reopen a decision. An observed move to another set or a non-equivalent number change on a linked record must wait for review before changing accepted Card identity; equivalent formatting alone does not require review.
- Use a local visual comparison for incoming images and reuse saved embeddings only when they are valid for both compared images and models. Cache reusable comparison material by image version where needed to avoid fetching Final images for each candidate. Add no paid Gemini calls for deduplication; normal catalog embedding work remains separate.
- Calibrate local comparison against operator-confirmed duplicate pairs and similar but distinct printed designs. Similar Champion/Finalist/Top 4 images may create reviews, but must never auto-merge. No numeric similarity threshold or untested speedup is fixed by this spec.

### Card Merge and reference preservation

- Require confirmed same-print identity before a merge. Prefer the uniquely eligible Asia-created Card as survivor; if that preference does not determine one Card, require an Admin survivor choice. Do not substitute an oldest-ID rule.
- Merge atomically with current-state checks and compatible locking across ingestion, Admin edits and merges. Preserve transactional owner locking for same-set match/create decisions: removing printed-number uniqueness must not allow two sources to create the same Card concurrently. Prevent a source record from attaching to conflicting Cards, use consistent lock order for multi-Card changes, and recheck stale observations. Abort or defer unsafe conflicts rather than partially moving references, losing data or relying on a uniqueness exception as the merge algorithm.
- Add duplicate Inventory Entry quantities per Collection and preserve every binder Slot, deriving binder quantities from Slots. Add duplicate wishlist requested quantities. Coalesce Trade rows where necessary while preserving total offered Cards, quantities, sides and source Collections. A confirmed identity-only merge may rewrite locked Trade references without invalidating their acceptances.
- Preserve all current Card references, including Inventory Entries, binder Slots, wishlists, Trades, scan feedback, embeddings and embedding batch associations. Preserve valid catalog and user-supplied embeddings according to their actual image/model associations; do not keep an unrelated catalog vector merely because it was on the surviving row. Current finish-variant tables are not part of the model.
- A protected Admin edit survives a merge with an unprotected duplicate, even when the protected row retires. If both have conflicting Admin edits, prefer the Asia-created survivor’s edits or otherwise the Admin-selected survivor’s edits. Retain retired values, source links, affected-reference evidence and before/after values for manual repair; automatic unmerge is not included.
- Delay only an affected merge while either Card has an active embedding job or unfinished or unresolved result collection/application. Provider completion alone is not enough if paid results are not safely applied. Keep that job and its result tracking; do not cancel, discard or resubmit paid work to make the merge proceed. Preserve independent progress for other eligible work.

### Public links, permissions and reports

- Use internal Card IDs for new public Card links and update all first-party callers and contracts that currently assume set plus number is a unique public lookup. Retire old set-and-number public links deliberately; bookmark compatibility for those links is not required.
- Retired internal Card IDs must resolve to their surviving Card and must never be reused for another Card. Preserve the existing authorization and Published checks after resolution. Redirects for internal IDs do not imply retaining old number-based URLs.
- Expose review, linking, survivor choice and merge outcomes through the Admin app’s existing authenticated catalog workflow. Show enough source evidence and aggregate impact to decide safely, without expanding access to private holdings or exposing raw source pages through user-facing catalog reads.
- Report completed work, pending identity reviews, genuinely missing images, hosting-only work and real retryable errors separately. No additional generic job engine or separate per-Card restart-progress module is required.

### Start, Restart and error handling

- Keep the existing run identity, admission protection, worker authentication, dispatch ownership and no-live-worker-interruption rules. Start and Restart invoke the shared eligible-work behavior; a restarted repair pass reselects current unfinished state rather than trust an old snapshot.
- A successful Asia-availability check can leave a Collector Card non-Final, so it can repeat on Restart. Do not promise failed-only item retries or add per-run Card success receipts solely to suppress such rechecks. Preserve outer checkpoints and existing embedding job state where they still have a real purpose.
- Keep completed writes and hosted images after a failure. Genuinely missing images finish with warnings and remain non-Final. Real source or storage errors remain visible and retryable, allow unrelated ingestion and eligible later work to finish when safe, then produce a truthful partial-failure report.
- A failed fetch means unknown availability, not source absence. Do not delete known records, clear usable images or claim successful checks after an error. Shared admission, configuration or persistence failures that prevent safe progress remain hard errors rather than fabricated per-Card successes.
- Adapt existing runner integration so an early source error does not automatically prevent every safe later action. Retain all current safeguards for unknown embedding acceptance and duplicate-charge warnings; do not let another error hide those warnings or cause an automatic resubmission of an uncertain paid job.

### Rollout dependency

- Treat this as one effort with shared foundations, not two independent identity models. Build source-record links and trustworthy image provenance/readiness first. Existing records with unproven source IDs or image origin need an evidence-backed backfill; do not mark them Final by guessing from current ownership labels.
- After those foundations, implement shared repair/discovery behavior and runner integration. A safe Card Merge operation can be built alongside that work. Run production duplicate cleanup only after both ingesters recognize saved source links and the merge operation passes its reference-preservation checks.
- Implementation can include migrations, a controlled backfill procedure and cleanup previews, but production migration, live validation, ingestion and actual cleanup each require separate execution approval. Do not treat the ready-for-agent label as permission to change live data.

## Testing Decisions

### Primary test seam

- Use the existing Admin catalog-workflow HTTP/worker/Postgres harness as the main feature test seam, extended to execute the production Card ingestion module. Control real external sources, image storage and paid providers at their adapter seams. Use the repository’s compose Postgres, not mocked SQL or a hand-provisioned database.
- The existing saved-step-restart feature test uses injected steps that seed data. Retain it for admission, authentication, dispatch ownership and checkpoint protocol proof, but do not claim it exercises source repair. New ingestion proof must not replace the production ingestion/mutation path with steps that manufacture the asserted database results.
- Exercise the same production interface for normal operation and restart. Add no public test-only entry point, inspection hook or parallel implementation of the policy. Keep the number of feature seams small; the workflow/worker path owns combined identity, repair, progress and persistence outcomes.

### Observable feature proof

- Prove the readiness matrix: known Final records cause no detail/freshness requests; validated unhosted images cause hosting-only work; Asia metadata with a Collector image stays non-final; and preferred-image failure preserves the working fallback. Treat listing discovery and genuinely new or unresolved records as separate allowed work.
- Prove one shared logical listing pass, repair-before-new-Card insertion and repeated-run idempotency. Use source/request observations to verify the agreed externally observable network contract, not arbitrary internal method counts or private planner objects.
- Reproduce the reported conflict with an existing Asia energy and an unrelated numeric Collector-created Card, including one later promoted to Asia metadata. Show that a known exact identity is not rejected because of the unrelated Card, while real ambiguity still changes nothing destructively.
- Cover the verified S10b and S8a energy mismatches, numeric padding, preserved nonnumeric source numbers, same-name different-number non-matches, and shared-number Champion/Finalist/Top 4 designs. Distinguish candidate generation from identity approval; a negative control must prove no automatic merge, not forbid a legitimate review suggestion.
- Prove review holds without a temporary Card, persisted matches and non-matches, reopened decisions, linked-record identity changes, and required-image unavailability. Ensure a held unlinked record remains trackable while a record waiting only for review does not get re-ingested.
- Inject a real source or storage error, finish independent work, then Restart using saved state. Verify retained writes, hosting-only recovery, safe primary takeover, a concurrent Admin edit, honest partial-failure reporting and no claim of failed-only retry.
- Test merging through the Admin command path against real Postgres with colliding Inventory Entries, Slots, wishlists and Trade rows. Verify exact conserved quantities, unchanged locked Trade acceptances, feedback and embedding associations, source links, retired-ID resolution and atomic failure on unsafe conflicts.
- Test an active embedding job blocking only its affected merge, preservation of known provider jobs, and continued unknown-acceptance warnings. Ordinary image-model use must remain disabled in the test environment; no real paid calls are part of the checks.
- Test ID-based Card lookup, the intentional retirement of old number-based public links, caller updates, unauthorized review/merge attempts, Published filtering and the absence of private holdings/raw source content in public responses.

### Focused tests and prior art

- Keep parser and source-adapter tests for their own HTML/protocol contracts, existing ownership and source-takeover tests for protected metadata, and image tests for version changes, pending uploads and delayed writes. Retain independent guarantees; do not repeat the entire feature at every layer or delete tests because a broader test exists.
- Prior art includes the catalog saved-step-restart and worker admission tests, Asia source-policy and image-hosting tests, Collector held-image and numeric/text-number tests, and catalog image-upload route tests. Extend their fixtures and helpers where they already express the real behavior.
- Use controlled fixture pages and real decodable image fixtures, with operator-confirmed positive pairs and distinct-design negative controls. Do not present crafted parser markup as first-party evidence or derive expected identity decisions from the matcher under test.
- Calibrate the local comparator before relying on its no-candidate result to create Cards automatically. Measure request reductions on a fixed representative fixture; do not use wall-clock-only assertions or claim production speedups from those tests.
- Follow the existing verification entry points for affected backend, Admin and user-app work, including required authenticated end-to-end checks before merge. Report failed or skipped checks honestly. No tests have been implemented or run merely by publishing this spec.

## Out of Scope

- Automatic identity approval for number mismatches, name-only review candidates, fuzzy automatic merges, or combining distinct designs/Reprints across Expansion Sets or print editions.
- Card Variant/finish-specific ownership, additional regions, an unsupported third-source plugin system, or a general master-data-management platform.
- A separate restart-progress module, a failed-only item ledger, generic workflow-engine replacement, or a promise that every successful non-final check is skipped on Restart.
- Routine freshness downloads or hosted-object checks for Final Cards, a new explicit refresh feature, or a new periodic freshness schedule. Existing Admin protections and independent maintenance responsibilities must not be removed as a shortcut.
- New paid Gemini calls for duplicate detection, a new embedding model, replacement of existing batch/acceptance safeguards, or automatic unmerge after later user activity.
- Compatibility for retired set-and-number public URLs, broader Admin access to private holdings, actual production cleanup, live ingestion, live provider calls or deployment authorization.

## Further Notes

- Current state at specification: the design is approved, but the new source-record/readiness/merge behavior is not implemented. The original Asia conflict guard and source-wide loops remain in the code. This spec does not claim the production failure is fixed.
- The operator verified 16 duplicate basic-energy pairs: S10b Collector 094–101 and S8a Collector 031–038 correspond to Asia type-coded energies. Champions Festival has the reported S-P/389 mismatch and must use the same evidence-based review rule before a merge; matching names/tags alone are not sufficient proof of printing identity.
- Saved first-party Collector pages show its own Card number fields contain the disputed numeric entries and also the nonnumeric Mew values R/RGB, G/RGB and B/RGB. Collector is not numeric-only; the reason for its numbering choices is unknown. Source IDs, displayed numbers and printed numbers must remain distinct.
- Shared foundations come before both ingestion changes and merge execution. A one-time backfill can still require a broad source/image validation pass; steady-state savings follow only after trustworthy links and proof exist. No production speedup ratio has been measured.
- Decision authority: [domain glossary](../../GLOSSARY.md), [ADR-0030](../../docs/adr/0030-card-identity-is-independent-of-source-numbers.md) and [ADR-0031](../../docs/adr/0031-card-ingestion-repairs-persisted-source-and-image-state.md). The test seam follows their already-approved production-interface approach; no additional interview or independent test-only seam is required.
- Primary-source context: [MTGJSON identifiers](https://mtgjson.com/data-models/identifiers/) separates source identifiers; [OpenRefine reconciliation](https://docs.openrefine.org/manual/reconciling) retains reviewed entity links; [Wikidata merge guidance](https://www.wikidata.org/wiki/Help:Merge) preserves retired identifiers through redirects. These sources support the design vocabulary, not a claim about their complete importer algorithms. Live Collector pages were blocked during research; its disputed number fields were verified in saved source HTML, not inferred from crafted parser fixtures.
- This specification adds one ready-for-agent tracker entry. It does not create implementation child tickets, authorize a live run, or supersede the remaining metadata/image protections in ADR-0021.
