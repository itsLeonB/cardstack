---
version: 1
slug: "frontend-src-routes-authenticated-matches-tsx"
primary_target: "frontend/src/routes/_authenticated/matches.tsx"
related_targets: ["frontend/src/components/matches/match-form.tsx","frontend/src/routes/_authenticated/matches/new.tsx","frontend/src/routes/_authenticated/matches/$matchId.tsx"]
---

# Match recording

Mode: Operate. Signed-in players record one played game, resume a private saved Match, and explicitly finish it. Extend Cardstack’s existing application. The user chose a list and editor, mainly for entry after play. On phones, show either history or the editor, with a clear return link.

## Direction contract

**THESIS:** One played game, one private record. Saving never means finishing.

**OWN-WORLD:** Preserve current Figtree/Instrument Sans, neutral surfaces, amber primary actions, full borders, catalog tiles and light/dark theme tokens. Players use phones and desktops after play under varied room light; keep both themes.

**STORY:** Open Matches, select New Match, choose a personal Deck, enter optional opponent and game details, save, resume after reload, choose a result, and press Finish Match. Finished records show saved details without edit controls.

**FIRST VIEWPORT:** Existing PageHeader with New Match action; desktop history in a narrow left column and the selected record in the right. The editor begins with Your Deck and played date, followed by opponent identity, first player and notes. Save and Finish remain distinct. Mobile shows the active editor without a long history above it.

**FORM:** seed: none (pinned), user chose “List and editor” with “Deck / date / event”, “Opponent / first / notes”, “[Save] [Finish]”.

**FINISH:** "unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance". This is an extension: preserve the incumbent visual system; do not create or replace DESIGN.md.
