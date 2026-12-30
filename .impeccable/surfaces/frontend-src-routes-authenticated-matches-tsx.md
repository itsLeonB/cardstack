---
version: 1
slug: "frontend-src-routes-authenticated-matches-tsx"
primary_target: "frontend/src/routes/_authenticated/matches.tsx"
related_targets: ["frontend/src/components/matches/match-form.tsx","frontend/src/routes/_authenticated/matches/new.tsx","frontend/src/routes/_authenticated/matches/$matchId.tsx"]
---

# Event recording

Mode: Operate. Signed-in players record private BO1 Rounds inside one-day Events. This extends the current Matches workspace, not its visual identity. Preserve all standalone history without guessed grouping.

## Direction contract

**THESIS:** One Event owns the Deck and date; each Round records one started game. Recording a result finishes the Round, without a separate Finish action.

**OWN-WORLD:** Preserve Cardstack’s Figtree/Instrument Sans, amber primary buttons, neutral surfaces, full borders, catalog selection tiles, and light/dark themes. Players record after play on phones and desktops under varied room light. Green Win and red Loss/Double Loss add semantic result roles, always with text.

**STORY:** Open Matches, create a named Event with local-today date and a personal Deck, add numbered Rounds within it, save an Unknown opponent or complete catalog-based details, reload and resume, then save the result. Older standalone Matches remain reachable as separate history.

**FIRST VIEWPORT:** Existing PageHeader with New Event action. Event groups span the workspace, with newest visible Event expanded. Each group header shows name, date and recorded Deck; its body lists Rounds in number order and ends with Add Round. Desktop may place an editor beside history; mobile shows the editor with a clear return action. Show the recorded Deck name without an ID. Distinguish same-name picker choices with Build 1, Build 2, and so on.

**FORM:** seed: none (pinned), ticket requires “/matches as an Event-grouped workspace” with “recording actions within their Event.” Retain the existing app and list/editor composition; do not run a layout or visual-world tournament. Signature interaction: expanding an Event reveals its numbered Rounds and local Add Round action. First player uses Me/Opponent chips with zero or one selected; no selection means Unknown. Result uses Win/Loss/Double Loss chips with zero or one selected; no selection means In Progress. Selected chips use the primary action palette; no decorative motion.

**FINISH:** "unreviewed and undocumented is unfinished; this build ends with the finish review, the verdict, DESIGN.md, and every shipping raster carrying its provenance". This is an extension; preserve the incumbent visual system without adding or replacing DESIGN.md. No new raster assets.
