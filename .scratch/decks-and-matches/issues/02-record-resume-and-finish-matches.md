# 02: Record, resume and finish matches

**What to build:** Let a player record one played game as a private Match, resume it later and explicitly finish it with its actual result. No multi-game contest or child game records are needed.

**Blocked by:** 01: Create and edit personal Decks.

**Status:** ready-for-agent

**Approved spec:** [CARD-24](https://app.plane.so/leonb/projects/4ffee105-1bc8-4425-a040-ff65689c1d9a/issues/513725dc-6b73-4854-9736-f3439e90c8ba). This local ticket remains as revised history; track new work in Plane.

## Entry and resumption

- [ ] Start a Match using the owner's personal Deck. Record an editable played date defaulting to today, optional event name, optional who-went-first (owner, opponent or unknown), and optional notes. Allow several In Progress Matches and resume any after reload.
- [ ] Record opponent Key Pokémon with the same grouping and naming rules as personal Decks. Keep their optional Deck name override and smaller Key Pokémon text. Allow Unknown Key Pokémon and later entry. Keep these details within the Match, not an opponent library; do not collect a separate opponent person name or require their account.
- [ ] Save the personal Deck identity and its recorded details in the Match. Later personal Deck edits do not rewrite history; separate personal Decks with matching Key Pokémon remain distinct.
- [ ] Display saved Matches newest first by played date with In Progress or Finished status and enough details to open or resume a Match. Filtering and deletion belong to later tickets.

## Finishing a played game

- [ ] Keep the Match In Progress until the owner selects Finish. Require one directly selected result: Win, Loss or Double Loss. Double Loss means both players lose and remains distinct from ordinary Loss.
- [ ] Keep notes optional for every result, including Double Loss. Do not offer Draw, compute results, add timers or require an override reason.
- [ ] Persist the selected result and Match details after reload. Only record games that started; concessions during play can produce Win or Loss. Unplayed concessions, agreed unplayed results and byes remain outside scope.
- [ ] Allow changes while In Progress. Correction of a Finished Match belongs to ticket 03. Do not add BO1/BO3 controls, child Match Game records, game sequences, score aggregation or override flows.

## Safety and proof

- [ ] Only the owner can read or change Matches and notes, including through direct requests. Match recording changes no Collection, Inventory Entry or Master Inventory.
- [ ] Use existing authenticated browser/API tests and real-Postgres persistence/privacy checks. Prove save/resume after reload, each direct finished result, rejection of invalid or absent finished results, and saved Deck details surviving personal Deck edits. Do not add test-only production interfaces or duplicate proofs across layers.
- [ ] Treat supported outcomes as approved personal tracking policy, not a verified rule for every tournament. Live entry must not imply permission to use a phone during sanctioned play. Exclude structured events, unplayed results, sharing and statistics.
