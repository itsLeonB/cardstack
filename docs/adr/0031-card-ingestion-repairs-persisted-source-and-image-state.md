# Card ingestion repairs persisted source and image state

Accepted design; implementation pending. One Card ingestion module owns source matching, repair selection and image preference, following [ADR-0011](0011-domain-owns-business-logic-and-data-access-adapters-are-for-interchangeable-infrastructure.md) and [ADR-0030](0030-card-identity-is-independent-of-source-numbers.md). Source adapters fetch and parse records; manual and durable ingestion share the domain policy rather than duplicate it across source loops and the runner.

Full-source reruns currently fetch completed Cards before deciding to skip metadata writes. Repairing persisted source/image state gives locality to those decisions and leverage across callers. It should reduce repeated detail requests, image downloads and writes; it does not remove listing discovery or establish a measured speedup.

## Source repair and hosting are different work

A valid source image has been fetched, decoded and checked against known placeholders. A Final Card also has a confirmed Asia source record and a successfully hosted Asia image; a source URL, metadata owner or legacy image key alone does not prove that state.

| Saved state | Routine work |
| --- | --- |
| Confirmed Asia record and validated, hosted Asia image | Skip source ingestion and image freshness checks |
| Confirmed Asia record and validated Asia image awaiting hosting | Host the image without repeating source ingestion |
| Asia record without a usable Asia image | Check Asia for a usable image, then use Collector as image fallback |
| Collector record with a usable image | Look for an Asia record; retain the working Collector image until a preferred Asia image is hosted |
| Collector record without a usable image | Try Asia first, then Collector; host a usable image when one becomes available |

Resolve source identity through ADR-0030 before applying a newly found Asia record. Image fallback does not transfer metadata ownership or override Admin protections. Validated Collector images awaiting hosting also need no repeat Collector detail ingestion; checking for a preferred Asia record remains separate.

Routine runs trust saved validation, image provenance and successful-hosting evidence. They do not re-fetch Final images, and this change adds no explicit refresh action. External object deletion or upstream changes can therefore remain unnoticed until another operation detects them. Unproven legacy image provenance needs validation before a Card qualifies as Final.

## Share discovery and restart policy

Read paginated source listings once per run and share those results across repair and new-Card discovery. This pass may precede repair to find previously unknown Asia records; add genuinely new Cards after repairing existing Cards. Do not perform a full source scan for each non-Final Card.

Start and Restart reselect eligible work from persisted Card Source Record and image state. Do not add a separate restart-progress module or failed-only item ledger: a successful check can leave a Collector Card non-Final, so repeating that check is expected. Keep the existing runner responsible for scheduling, outer checkpoints and truthful outcomes; it still needs integration changes to call the shared ingestion flow.

Track unfinished source records even when they have no Card yet. Retry unfinished validation or hosting; a record waiting only for Admin review does not need repeated source ingestion. A valid observation awaiting only hosting does not need another source-detail fetch.

## Report incomplete work without stopping independent work

Genuinely missing images leave work non-Final and finish with warnings rather than fail the run. Real network or storage errors leave affected work retryable, allow unrelated ingestion and eligible later work to finish, and produce a partial-failure report. A failed fetch means unknown availability, not proof of absence; preserve known records and working images.

Existing Admin/image guards and embedding acceptance protections remain in force. This design adds no paid image-model calls for duplicate detection; ordinary catalog embedding work stays separate. Do not add a generic workflow engine.

## Build shared foundations before cleanup

Align this ingestion design with the merge policy before implementing either. Build source-record identity and image-provenance/validation evidence first; then implement repair-first ingestion and its runner integration. A safe Card Merge operation can be built alongside that ingestion work once the shared foundations exist. Run production duplicate cleanup only after both are ready, so future ingestion recognizes the saved source links instead of recreating duplicates.

A one-time source/image backfill may still need a broad validation pass. Verify the new behavior through the production interface: Final Cards cause no detail/image requests, valid unhosted images cause hosting-only work, discovery shares listing results, fallback preserves working images, and failure/restart retains completed writes and later Admin edits.
