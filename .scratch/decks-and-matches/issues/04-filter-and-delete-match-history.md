# 04: Filter and delete match history

**What to build:** Let a user find matches in their private history and permanently remove a mistaken match without changing their Decks or other records.

**Blocked by:** 02: Record, resume and finish matches.

**Status:** ready-for-agent

**Approved spec:** [CARD-24](https://app.plane.so/leonb/projects/4ffee105-1bc8-4425-a040-ff65689c1d9a/issues/513725dc-6b73-4854-9736-f3439e90c8ba). This local ticket remains as revised history; track new work in Plane.

- [ ] Show the owner's history newest first by played date and filter by their personal Deck and In Progress or Finished status. Apply the filters together, preserve the selected personal Deck's identity when builds share Key Pokémon, and show a clear empty result.
- [ ] Open a match from filtered history to view it or resume it when In Progress. Keep its saved historical Deck details rather than replacing them with the current Deck name or Key Pokémon.
- [ ] Require confirmation before the user permanently deletes a single-game Match. Cancelling the confirmation changes nothing; confirmed deletion removes the match from history and leaves its personal Deck, other matches and owned quantities unchanged.
- [ ] Apply owner isolation to history, filters, individual records and deletion, including direct requests. When archived Decks become available, their matches remain discoverable; do not require the completed-match correction feature to implement this slice.
- [ ] Automated checks cover combined filters and ordering, isolation, persisted deletion and preservation of unrelated data. A browser journey filters history and cancels then confirms deletion. Do not add statistics, extra filters, sharing or an opponent library.
