# 03: Correct completed matches

**What to build:** Let the owner correct a Finished single-game Match directly without deleting the record or changing other Matches.

**Blocked by:** 02: Record, resume and finish matches.

**Status:** ready-for-agent

**Approved spec:** [CARD-24](https://app.plane.so/leonb/projects/4ffee105-1bc8-4425-a040-ff65689c1d9a/issues/513725dc-6b73-4854-9736-f3439e90c8ba). This local ticket remains as revised history; track new work in Plane.

- [ ] Edit and persist the played date, optional event name, optional notes, optional who-went-first, opponent Deck details and personal Deck choice. Do not collect a separate opponent person name.
- [ ] Correct the result directly to Win, Loss or Double Loss. Keep notes optional and the Match Finished with a valid result. Do not add child games, Draw, computed scores, required reasons or override confirmation.
- [ ] Change saved Deck details only through an explicit Match edit. Unrelated personal Deck edits must not rewrite history. Preserve the association with the selected personal Deck even when another build shares its Key Pokémon.
- [ ] Show corrected details and result after reload. Allow the Match to retain an archived Deck once archiving exists. Reject other users' changes without altering the record, other Matches or owned quantities.
- [ ] Use existing authenticated browser/API tests and real-Postgres checks to prove direct result correction, optional-field edits, saved Deck details and owner isolation. A browser journey corrects a Finished Match and verifies the persisted result; no new test-only production interfaces are needed.
